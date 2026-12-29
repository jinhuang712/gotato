// Package hostlink is where the core hands the host calls it keeps for the
// service that hosts its Sessions, so they are not part of the core's API
// (decision 048).
//
// A Runner builds a Session from a Record, gives it the Feed of the Record,
// follows the messages a Run left queued with the next Run, and publishes its
// own Events; a Record and its writer number and store the Events of a
// Session: calls that only a host and the layers below it need, and that a
// library user could call by mistake if they were methods of the core. Each is
// a function value the core sets in its init, in the way grpc-go's internal
// package does. A package that uses one (host, testkit, record, compaction,
// store) asserts its type once, when it is loaded, so a drift between the two
// fails the first program that imports both instead of a call in the middle of
// a Run:
//
//	var withFeed = hostlink.WithFeed.(func(*core.Feed) core.SessionOption)
//
// The types are the core's, and this package may not import the core (the core
// imports it), so each value is an any and its type is stated here, in the
// comment on it.
//
// The layers between the core and the host hand the host the calls only it
// makes in the same way, each set in the init of the package that declares
// it: store the options and calls that tie a Writer to its Instance,
// profile the document of the TaskSpec a Record keeps, and record the estimate
// of Messages and the Report of a live Session.
//
// Nothing here is a second API: a host outside this module cannot import an
// internal package. If a second host of Gotato Sessions is ever written, this
// package becomes its public package. It imports the standard library only.
package hostlink

// The host calls. Each is nil until the core is loaded, and set by its init.
var (
	// WithFeed is func(*core.Feed) core.SessionOption: the Session
	// publishes its Events to a Feed the host owns instead of one of its own.
	// When the Transcript is a Journal, that Journal (a store.Writer) is the
	// Feed's one sender of stored Events, and the Session sends its deltas.
	WithFeed any
	// WithRunStart is func(func(models.RunID)) core.SessionOption: the
	// Session calls it with each Run's ID as the Run starts.
	WithRunStart any
	// NewInbox is func() of an inbox: the messages that wait for a Run and the
	// keys that pause it, which the host owns for as long as Runs follow one
	// another. The type is the core's, and the host has it as the interface
	// core.hostInbox spells out.
	NewInbox any
	// WithInbox is func(an inbox) core.SessionOption: the Session takes its
	// messages and its pause from the inbox, and leaves in it what its Run did
	// not take, instead of dropping that when the Run or the Session ends. A
	// Prompt then returns once its Run ended, however long that takes.
	WithInbox any
	// WithRequestID is func(string) core.SessionOption: the caller's
	// identifier of the request that makes the Session run.
	WithRequestID any
	// WithDeferToolSets is func() core.SessionOption: NewSession skips resolving
	// ToolSets, and the first Run resolves them.
	WithDeferToolSets any

	// FillInbox is func(*core.Session, []core.PendingNotice): before the Run it
	// readies the host's inbox, with the notices that wait in the Record, and
	// drops what the queues have no room for (queue_full).
	FillInbox any
	// RunNext is func(context.Context, *core.Session) (core.RunResult, error):
	// Prompt with the first message that the Run before left in the inbox,
	// committed with the source it was queued under. It drops the message when
	// the Run failed before it committed that (run_failed).
	RunNext any
	// SettleInbox is func(*core.Session, core.DropWhy) bool: after the Run it
	// takes the inbox back, without the notices, and reports whether messages are
	// left for a Run that follows. It drops them when it is given a reason.
	SettleInbox any
	// Send is func(context.Context, *core.Session, models.Message,
	// core.MessageSource, string) error: Steer, FollowUp or Interrupt, as the
	// source says, for the request of the given ID, which the message's Events
	// name.
	Send any
	// Withdraw is func(*core.Session, models.MessageID) (models.Message,
	// error): it takes back a Steer or a FollowUp that still waits.
	Withdraw any
	// WriteEvents is func(context.Context, *core.Session, []core.Event)
	// ([]core.Event, error): writes stored Events through the Session's Journal,
	// stamped with the open Run and Turn, under events.mu.
	WriteEvents any
	// StatusOf is func(models.ErrorCode) core.RunStatus: the status of a Run
	// that a failure with the code ended.
	StatusOf any
	// MaxNotices is func(core.Limits) int: how many notices may wait in a
	// Session of the Limits, whose zero fields are the defaults.
	MaxNotices any
	// Published is func(*core.Session) uint64: how many Events the Session
	// has published.
	Published any
	// FeedLast is func(*core.Feed) uint64: the Number of the last stored
	// Event a Feed was given, which counts a Run that stored nothing.
	FeedLast any

	// NewFeed is func(core.EventSource) *core.Feed: the Feed of one Record.
	NewFeed any
	// NewInstanceFeed is func() *core.Feed: the Feed of an Instance, which
	// mixes every Session's Events with its own.
	NewInstanceFeed any
	// MirrorTo is func(*core.Feed, *core.Feed): every Event published to
	// the first is also published to the second.
	MirrorTo any
	// SetLabel is func(*core.Feed, string): the label that goes with every
	// Event of a Feed when it is mirrored.
	SetLabel any
	// Publish is func(*core.Feed, core.Event): puts an Event in every
	// subscriber's queue.
	Publish any
	// PublishLabeled is func(*core.Feed, core.Event, string): Publish with
	// the label a subscriber's filter sees.
	PublishLabeled any

	// QueueNotice is func(context.Context, *core.Session, models.Message)
	// (uint64, error): it queues a notice Message of any source and kind, as
	// Session.Notice does, for the host that speaks for Gotato (time_away).
	QueueNotice any
	// SubscribeVerify is func(func(context.Context) error)
	// core.SubscribeOption: a Session's stream runs the check after every
	// read from the source that returned Events, and ends with its error.
	SubscribeVerify any
	// SubscribeLabelFilter is func(func(core.Event, string) bool)
	// core.SubscribeOption: it keeps only the Events for which keep returns
	// true, given the label of the Feed the Event was mirrored from.
	SubscribeLabelFilter any
)

// The calls of the core that record and store make, as the Record and its
// writer number, name and store Events. Each is nil until the core is loaded,
// and set by its init.
var (
	// WithNumber is func(core.Event, uint64) core.Event: a copy of the
	// Event whose Number is the given one.
	WithNumber any
	// WithSession is func(core.Event, models.SessionID) core.Event: a copy
	// of the Event whose SessionID is the given one, when it has none.
	WithSession any
	// WithoutBody is func(core.Event) core.Event: the Event as subscribers
	// and the retained window see it, a ToolResultSpilled without its Body.
	WithoutBody any
)

// The calls of package store that only the host makes, as it ties a Writer to
// its Instance: the options it makes a Writer with, the load and the claim of a
// Record as two steps, so it can decide between them, and the bound of one
// write. Each is nil until store is loaded, and set by its init.
var (
	// WithGuard is func(func() error) store.WriterOption: the Writer runs the
	// guard before every write, and stops without writing when it fails.
	WithGuard any
	// WithPublisher is func(func(core.Event)) store.WriterOption: the
	// Writer hands every Event it writes to the publisher.
	WithPublisher any
	// LoadWriter is func(ctx context.Context, records store.Records, id, instance
	// string, options ...store.WriterOption) (*store.Writer, error): the Writer of
	// a stored Record for the Instance named, which holds no Claim yet.
	LoadWriter any
	// ClaimWhyOf is func(*record.Record) core.ClaimWhy: why an Instance that
	// waited for nobody claims the Record.
	ClaimWhyOf any
	// Claim is func(*store.Writer, context.Context, core.ClaimWhy,
	// func(core.Event)) error: it claims the Record of a Writer that was loaded,
	// or that released it and kept it in memory, and hands every Event written
	// from then on to the func.
	Claim any
	// ClaimIdle is Claim that releases the Record in the same write.
	ClaimIdle any
	// WriteTimeout is time.Duration: the bound of one write of a Writer, which
	// the host also puts on the last write of a Run.
	WriteTimeout any
)

// The calls of package profile that only the host makes, as it keeps the
// TaskSpec a Session was opened for in the Record. Each is nil until profile
// is loaded, and set by its init.
var (
	// EncodeTaskSpec is func(profile.TaskSpec) ([]byte, error): the TaskSpec
	// as a document, as a store keeps it and a Record keeps the one a Run used.
	EncodeTaskSpec any
	// DecodeTaskSpec is func(string, []byte) (profile.TaskSpec, error): the
	// document stored under the name read back as a TaskSpec; an empty name
	// takes the document's own.
	DecodeTaskSpec any
)

// The calls of package record that are no part of its API: the host's, as it
// rewinds, forks, clones, settles and inspects a Session, and the estimate of
// Messages, which compaction takes too. Each is nil until record is loaded, and
// set by its init.
var (
	// EstimateTokens is func([]models.Message) int: the bytes the model
	// reads of the Messages, over 4. Package compaction sizes its budgets with
	// it too.
	EstimateTokens any
	// Rewind is func(*record.Record, []record.Entry, RewindPoint, []string)
	// (core.SessionRewound, error): it takes the Record back to the point,
	// read from the Record's whole log, without the waiting notices of the
	// kinds given.
	Rewind any
	// StillWaiting is func(*record.Record, []models.MessageID)
	// []models.MessageID: those of the messages given, which a live inbox of the
	// host holds, that wait in the Record too. A claim of the Record that comes
	// after does not drop them.
	StillWaiting any
	// EntriesBefore is func([]record.Entry, models.MessageID)
	// ([]record.Entry, error): the Entries of a Record's whole log from before
	// the Run that a user Message started.
	EntriesBefore any
	// EntriesAt is func([]record.Entry, uint64) ([]record.Entry, error): the
	// Entries of a Record's whole log up to and including Entry at.
	EntriesAt any
	// ViewRecord is func([]record.Entry) (*record.Record, error): a Record for
	// reading, rebuilt from the Entries of its log.
	ViewRecord any
	// Clone is func([]record.Entry, string, []string) (*record.Record, error):
	// a Record with the ID given, not stored yet, whose log starts with a copy
	// of the Entries, without the waiting notices of the kinds given. An open
	// Run at the end of the Entries fails with busy.
	Clone any
	// CloneAt is func([]record.Entry, string, []string) (*record.Record, error):
	// like Clone, except an open Run at the end of the Entries is settled
	// honestly as interrupted so a fork cut mid-Run starts idle.
	CloneAt any
	// ReportOf is func(core.ContextInspection) record.Report: the Report of
	// the ContextInspection a live Session returns.
	ReportOf any
)

// MetadataStrategy is the key of core.ModelContext.Metadata under which a
// ContextBuilder names its strategy.
const MetadataStrategy = "strategy"

// The calls of package compaction that only the host makes. Each is nil until
// compaction is loaded, and set by its init.
var (
	// DescribeCompaction is func(*compaction.AutoCompactor, *record.Report,
	// models.ModelRequest): it fills in what the Report says of the compaction
	// of the next Run, which would send the request.
	DescribeCompaction any
	// SameRecord is func(context.Context, compaction.EntryLog, string, string)
	// (bool, error): whether the Record stored under the ID is still the one
	// with the epoch.
	SameRecord any
)

// The calls of the core that the inspection of a Record, the Recap of a
// compaction and the host's own notices make. Each is nil until the core is
// loaded, and set by its init.
var (
	// AssembleRequest is func(core.ModelContext, []models.ToolSpec)
	// (models.ModelRequest, string): the request a Session sends for a built
	// Context and the visible Tools, with its prefix hash.
	AssembleRequest any
	// RequestFor is func(*core.Session, context.Context, []models.Message)
	// (models.ModelRequest, error): the Request of the Session's InspectContext
	// if its Transcript held the Messages.
	RequestFor any
	// EstimateContext is func(core.ModelContext, models.ModelRequest)
	// []core.ContextPart: each part of the request built from a Context,
	// with its estimate in tokens.
	EstimateContext any
	// MessagesBytes is func([]models.Message) int: the bytes the model reads
	// of the Messages, the measure every estimate of their size starts from.
	MessagesBytes any
	// RequestBytes is func(models.ModelRequest) int: the bytes the model
	// reads of a request's instruction and tool definitions.
	RequestBytes any
	// NewNotice is func(models.NoticeSource, string, []models.ContentPart)
	// models.Message: a notice Message of the source and kind, of these Parts.
	NewNotice any
	// CutOffNotice is func(models.Message, models.ErrorCode, bool)
	// (models.Message, bool): the notice that follows a Cut-off reply and
	// tells the model why it stops there, and false for a reply that gets none.
	CutOffNotice any
)

// WithID is func(models.Message) models.Message: the Message with an ID, a new
// one when it has none. Package record gives one to each Message a Record
// starts with, as the core does to each a Run commits.
var WithID any

// RewindPoint is the point a Record goes back to: before the Run that the user
// Message MessageID started, or after it.
type RewindPoint struct {
	MessageID string
	After     bool
}
