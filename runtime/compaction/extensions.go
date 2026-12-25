package compaction

import (
	"context"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// This file holds the package's Extensions: the interfaces and function types a
// team implements to extend Gotato, with the values they are given.
// core/extensions_test.go fails when an exported interface or function
// type is declared in another file and is not listed there with a reason.

// The parts of a compaction. A Compactor is a frame that runs them in order
// and alone holds the guarantees; a part returns a value, and only the frame
// writes. A user replaces one without copying the rest. Whatever a part returns, the
// frame keeps its rules: see Compactor.

// SegmentStore is what a compaction reads from and writes to: the Context's
// Segments and tail, and the two batches that close a Segment and merge the
// oldest ones. *record.Record implements it, and so can any Transcript that
// keeps the originals a Segment refers to.
//
// Reads return what the Context holds now. A write is one batch: it closes or
// merges and writes the Checkpoint that lists the result together, and when it
// fails, nothing changed.
//
// A store may do more than it must, as *record.Record does. With Compactions()
// []core.Compaction, a Session sizes its Context at the rate the last compaction
// recorded until the provider counts again; without it, at one token for four
// bytes. With Get(key string) (string, bool), a Builder reads the Session's
// metadata (SegmentInfo.Get).
// [EXTENSION] a Transcript that is not a record.Record compacts through its own store.
type SegmentStore interface {
	// ID is the Session's ID, which the Events of a compaction carry.
	ID() string
	// Tail returns the Messages after the Segments: everything committed since
	// the last Checkpoint and what that Checkpoint kept.
	Tail() []models.Message
	// Segments returns the Segments the Context starts with, oldest first.
	Segments() []core.Segment
	// NextSegment is the number the next closed Segment gets.
	NextSegment() int
	// Position says where and when a Message was committed since the last
	// Checkpoint; ok is false for one it has no position for.
	Position(id models.MessageID) (core.MessagePosition, bool)
	// Emit publishes an Event about the Session at once, so that it tells of a
	// compaction while that lasts (compaction_started and the rest). ctx is that
	// of the compaction, for the write the Event takes.
	Emit(ctx context.Context, event core.Event)
	// CloseSegment closes segment and, in the same batch, writes the
	// Checkpoint whose Context is every Segment the Context holds, then
	// segment, then tail.
	CloseSegment(why core.CompactionWhy, segment core.Segment, tail []models.Message, compaction *core.Compaction) (core.Segment, error)
	// MergeSegments closes merged, which stands for the Segments it names in
	// Merged, and in the same batch writes the Checkpoint whose Context is
	// merged, then the Segments after the replaced ones, then tail. replaces
	// are the numbers of the Context's first Segments that merged takes the
	// place of.
	MergeSegments(why core.CompactionWhy, merged core.Segment, replaces []int, tail []models.Message, compaction *core.Compaction) (core.Segment, error)
}

// A record.Record is the SegmentStore Gotato ships, which the compiler checks
// here: package record cannot name this package, which imports it.
var _ SegmentStore = (*record.Record)(nil)

// compactionHistory and metadataReader are what a SegmentStore may do besides.
type compactionHistory interface {
	Compactions() []core.Compaction
}

type metadataReader interface {
	Get(key string) (string, bool)
}

// TurnState is what a Trigger sees before a model call.
type TurnState struct {
	Run  models.RunID
	Turn models.TurnNumber
	// Overflow is true when the provider refused the request as too long: the
	// one chance of the Turn to shorten it.
	Overflow bool
	// Tokens is the size of the Context the next call sends: the input and
	// output the last reply reported plus an estimate of what came after it,
	// or an estimate of everything and of the instruction and the tools.
	Tokens int
	// CeilingTokens is the ceiling in force, 0 for none.
	CeilingTokens int
	// SoftCeilingTokens is the soft ceiling, 0 for none: a size past which the
	// default Trigger compacts on a Run's first Turn only.
	SoftCeilingTokens int
	// SegmentTokens is what the Segments hold, and BudgetTokens the most they
	// may hold before the oldest merge. Both are estimated tokens (bytes over
	// 4), while the sizes above are the provider's. SegmentTokens is set on a
	// Run's first Turn and is 0 on the others.
	SegmentTokens int
	BudgetTokens  int
}

// Trigger says when a compaction is due. Due is asked once before each model
// call, and answers why: core.CompactionWhyPastBudget means only the oldest
// Segments are due to merge, any other reason that a Segment closes (and the
// Segments merge after it, if they pass their budget). The frame compacts at
// most once per Turn, whatever the answer, and ends a Run that is still past
// the ceiling after its compaction. It also compacts a Context that holds half
// the bytes of core.Limits.MaxTranscriptBytes, as past_ceiling, when the answer
// is that no Segment is due. CeilingTrigger is the default.
// [EXTENSION] a host decides when a Session compacts.
type Trigger interface {
	Due(ctx context.Context, state TurnState) (why core.CompactionWhy, due bool)
}

// CutInfo is what a Cutter knows besides the Messages.
type CutInfo struct {
	// WindowTokens is the Model's window, 0 when unknown, and CeilingTokens
	// the ceiling in force, 0 for none.
	WindowTokens  int
	CeilingTokens int
	// TokenRate is how many tokens the provider counted for one estimated
	// token (bytes over 4) of the stretch, 1 when it is not known.
	TokenRate float64
	// CurrentRun is the Run that is starting, empty when none is: its Messages are
	// not "the latest Run" when a tail is chosen.
	CurrentRun models.RunID
}

// Cutter says where the kept tail starts. Cut returns the index in stretch,
// the Messages since the last Checkpoint, of the first Message the tail
// keeps: the Messages before it are closed into a Segment. 0 closes nothing.
// The frame moves the index forward to a Turn boundary, so a tool call keeps
// its result, and back to keep a Run's last Turn. When the Context is past half
// of the bytes of core.Limits.MaxTranscriptBytes, or the provider refused the
// request as too long, it first moves it forward until the tail holds no more
// than a quarter of them. An index outside the stretch fails the compaction.
// TailBudget is the default.
// [EXTENSION] a host decides how much of the recent conversation stays word for word.
type Cutter interface {
	Cut(stretch []models.Message, info CutInfo) int
}

// SegmentInfo is what a Builder needs besides the closed Messages.
type SegmentInfo struct {
	// Number is the number the Segment will have.
	Number int
	// From and To are when the closed stretch began and ended, zero when
	// unknown. The frame stamps them on the Segment.
	From, To time.Time
	// Location is the time zone the Segment shows its times in.
	Location *time.Location
	// Recap is the text of the Recap that ends the Segment, empty when there is
	// none. The frame appends it, escaped, after what the Builder returns, so a
	// Builder only words its header by it.
	Recap string
	// BudgetTokens is the most the Segment should hold with its Recap, in
	// estimated tokens: half the Segments' budget, so that the next Segment
	// fits beside it. 0 means no limit. A Segment past it merges sooner.
	BudgetTokens int
	// Position says when a Message was committed.
	Position func(models.MessageID) (core.MessagePosition, bool)
	// Get reads a Session metadata value from the Record. It is nil for a
	// SegmentStore without Get. A Builder can use it to interpret tool results.
	Get func(string) (string, bool)
	// throughCall is the Compactor's ThroughCall, for the words of
	// CodeSegments. A Builder that wraps it passes the SegmentInfo on whole.
	throughCall bool
}

// words are those of the Session the Segment is for.
func (i SegmentInfo) words() words { return wordsIn(i.Location, i.throughCall) }

// Builder renders the closed Messages as a Segment: the Messages the Context
// holds in their place and the line of each tool call. The frame stamps Number,
// From, To, Source and Merged and the Message IDs, appends the Recap, and
// refuses a tagged Part whose text holds a tag, a ref (the form of package ref)
// that names nothing the Segment closes, or a Message that is not a plain user
// or assistant Message. CodeSegments is the default.
//
// A ref the frame checks is one in the two shapes CodeSegments writes: the
// `[result:<call_id> ...]` that ends a tool call line inside <tool_calls>, and
// a line `ref msg:<message_id>` inside <segment>.
// [EXTENSION] a host decides what a closed stretch keeps.
type Builder interface {
	Build(closed []models.Message, info SegmentInfo) (core.Segment, error)
}

// Picker says how many of the oldest Segments a merge replaces. Pick is asked
// only when the Segments together pass budgetTokens, which is in estimated
// tokens (bytes over 4), and there are at least two,
// and returns how many of the first Segments to merge: two or more, at most all
// of them. 0 merges nothing; anything else fails the merge. The merged
// Segment's Recap is a MergeRecapWriter's, or the digest built by code.
// OldestToHalf is the default.
// [EXTENSION] a host decides how much of the far past is folded at once.
type Picker interface {
	Pick(segments []core.Segment, budgetTokens int) int
}

// RecapWriter writes the Recap that ends a Segment. A writer that fails, or
// returns no text, leaves the Segment without a Recap. The Message it returns
// carries the Recap as its text and, for a model call, the call's Usage.
//
// A writer that asks a model has no model of its own to start with when an
// Agent turns it on: WithAgentModel gives it the Agent's, and Validate says
// whether it can work as set. A writer that needs neither returns itself and
// nil. They are methods and not a match on ModelRecap's type, so a user's
// writer that wraps a ModelRecap passes the Agent's model on, and a
// *ModelRecap is treated like a ModelRecap.
// [EXTENSION] a host writes the Recap its own way: another model, a template, a hand-written note.
type RecapWriter interface {
	Name() string
	WriteRecap(ctx context.Context, request RecapRequest) (models.Message, error)
	// WithAgentModel returns the writer set to use model, the Agent's Model, when
	// it asks a model and names none; any other writer returns itself. It must
	// not change the writer it is called on, which a Compactor shares.
	WithAgentModel(model models.Model) RecapWriter
	// Validate checks a writer that cannot work as set, such as a model Recap
	// with no Model, so a misconfiguration is an error at first use, not a
	// Segment that quietly has no Recap. nil means it can.
	Validate() error
}

// MergeRecapWriter is a RecapWriter that also writes the Recap of a merge of
// the oldest Segments, from their Recaps alone. A writer that is not one, such
// as TruncateRecap, leaves the merged Segment with a digest built
// by code (mergeDigest). ModelRecap is one.
// [EXTENSION] a Recap writer opts in to writing merged Recaps; ModelRecap is the one that does.
type MergeRecapWriter interface {
	RecapWriter
	WriteMergeRecap(ctx context.Context, request MergeRequest) (models.Message, error)
}

// Originals is where the originals of what compaction and the spill moved out
// of the Context are read from: the part of ReadBack that knows the store.
// ReadBack owns the IDs of the tools, the paging, the escaping, the read
// Effect and the wording; an Originals only finds Messages.
//
// OriginalsOf reads a record.Record and its log. Any Transcript that
// keeps the originals can supply its own. One that also has Segments()
// []core.Segment, as OriginalsOf's does, lets ReadBack search every Segment and
// tell the model which numbers it can read.
// [EXTENSION] a Transcript that is not a record.Record says where its originals are.
type Originals interface {
	// Ref returns the original a ref names, whole: a Tool Result Message with
	// the full text of its body, even a spilled one, or a Message of any other
	// role, a notice among them. It fails with ErrNoOriginal when nothing in
	// the conversation has the ref, and ErrRemoved when it had one that was
	// pruned. Any other error is a store failure: its text is never shown to
	// the model. The zero Ref asks what there is to read: it fails with
	// ErrNoOriginal, and the error's Hint() string, if it has one, is shown to
	// the model after the words of a ref that names nothing and a semicolon.
	Ref(ctx context.Context, r ref.Ref) (models.Message, error)
	// Segment returns the Messages the Segment n closed, in order, and
	// whether it returned them all: false when the store pruned the first
	// ones. It returns no Messages, with a nil error or ErrRemoved, when it
	// pruned them all, and ErrNoOriginal for a number no Segment has.
	Segment(ctx context.Context, n int) (messages []models.Message, complete bool, err error)
}

// segmentLister is what an Originals may do besides.
type segmentLister interface {
	Segments() []core.Segment
}

// spillReader is what an Originals may do besides: read a spilled result from
// the Message that stands for it, which says where its text is. Without it the
// result is looked for by its ref.
type spillReader interface {
	// whole returns message, with its full text when it is a spilled result, or
	// ErrRemoved when that text was pruned.
	whole(ctx context.Context, message models.Message) (models.Message, error)
}

// EntryLog is the part of Records that reads a Record's log. Every Records is
// one. The first Entry says whether a Record is still the one a reference
// names; one that also has the Load of Records says it from the Header when
// that Entry was pruned.
type EntryLog interface {
	Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error)
}

// recordLoader is what an EntryLog may do besides.
type recordLoader interface {
	Load(ctx context.Context, id string) (record.Loaded, error)
}

// RecapRequest is what a RecapWriter is asked to summarize.
type RecapRequest struct {
	// Segment is the number of the Segment the Recap ends.
	Segment int
	// Closed are the Messages the Segment closes.
	Closed []models.Message
	// From is when the closed stretch began, zero when unknown, shown in
	// Location (UTC when nil).
	From     time.Time
	Location *time.Location
	// Context is the request the next model call would send for the Session
	// as it is now: the same instruction, tools, Messages and cache hints. A
	// writer that asks a model builds its request from it, so the provider
	// reads the prefix from its cache. Nil when the caller supplied none
	// (compaction.WithRecapContext).
	Context *models.ModelRequest
	// SegmentBudgetTokens is the automatic limit for all Segments together
	// in provider tokens. Zero means the budget is fixed for this close.
	SegmentBudgetTokens int
	// afterRefusal says that the provider refused the request Context was cut
	// from as too long. A writer that wraps a ModelRecap passes the RecapRequest
	// on whole.
	afterRefusal bool
}

// MergeRequest is what a MergeRecapWriter is asked to write a Recap of.
type MergeRequest struct {
	// Segments are the Segments the merge replaces, oldest first. The first
	// may itself be a merged Segment, and then its Recap comes before the
	// others.
	Segments []core.Segment
	// Location is the time zone of the times the ask shows; nil means UTC.
	Location *time.Location
	// CacheKey is the key the Session's requests carry
	// (models.ModelRequest.CacheKey), for a writer that calls the Session's
	// provider, which may refuse a request without it.
	CacheKey string
}
