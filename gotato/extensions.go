package gotato

import "context"

// This file holds the package's Extensions: the interfaces a team implements to
// extend Gotato, with the values they are given (decision 058). Most replace a
// default, and six wrap the Loop at a fixed stage. gotato/extensions_test.go
// fails when an exported interface or function type is declared in another
// file and is not listed there with a reason.

// Model is the interface Gotato calls for a reply, as a stream of events.
// Stream starts a call and returns its ModelStream, or an error when the call
// could not start. The ctx ends the call. Config says what the model is: its
// name, the facts the runtime reads (the context window, the prompt cache
// retention) and its default sampling. A wrapper that embeds a Model
// forwards Config with it, so a fact is never hidden by a wrapper that forgot
// to pass it on.
//
// A Model written by hand, a fake in a test for instance, returns the zero
// ModelConfig when it has nothing to state. That is a valid answer: no
// window, which reads as unknown, so compaction has no ceiling trigger and
// runs only when the provider refuses a request as too long; no retention;
// no default sampling.
type Model interface {
	Stream(context.Context, ModelRequest) (ModelStream, error)
	Config() ModelConfig
}

// ModelStream is the events of one model call. One goroutine reads it: Recv
// returns the next event, and io.EOF after the last. The caller always calls
// Close, which releases the call.
type ModelStream interface {
	Recv(context.Context) (ModelEvent, error)
	Close() error
}

// Tool is one capability a Session can call. Spec describes it; Execute runs it.
//
// Spec is read when the Tool is resolved; return a stable value. The Session
// reads it once and keeps it: a root Tool's at NewSession, a ToolSource's Tools'
// at every Turn, a ToolSet's Tools' at every resolution. A host whose Tools
// change supplies them through a ToolSource or a ToolSet. A Tool that is nil,
// whose Spec panics or is invalid, or whose ID repeats another of its source
// fails its whole source: NewSession for a Tool of WithTools, the ToolSource or
// the ToolSet otherwise.
//
// Execute must honor ctx: the Session cancels it when the Run is aborted or the
// call passes its ToolCallDeadline. At the deadline the Run stops waiting: the
// call fails with deadline_exceeded, its outcome unknown, and the Run goes on.
// A Tool that ignores ctx runs on in its goroutine until Execute returns, and
// its late result is dropped. progress may be called from Execute to report text while the call
// runs; the Session bounds how much it keeps. An error from Execute, or a panic,
// becomes a failed ToolResult; a Tool reports a failure it wants the Model to
// read by returning a ToolResult with a failed Status.
//
// An error's text is not sent on: it may carry a host, a query or a secret. The
// failed ToolResult says "tool failed" with a code, unless the error implements
// PublicError, whose text the Model and every subscriber may read.
type Tool interface {
	Spec() ToolSpec
	Execute(context.Context, ToolUse, ToolProgressFunc) (ToolResult, error)
}

// ToolSet is a named group of Tools from one source, such as an MCP server. It
// is a grouping, not the unit of loading: the Model loads its Tools one by one
// with search_tools, unless the ToolSet is installed active. Resolution must
// be deterministic, and a failure must not partially register the returned
// collection: a ToolSet whose Tools fails, or that returns one bad Tool (see
// Tool), is unavailable as a whole. A Tool's ID in the Session is
// "<set>.<tool>".
type ToolSet interface {
	Spec() ToolSetSpec
	Tools(context.Context) ([]Tool, error)
}

// ToolSource supplies Tools whose set may change between Turns. The Session
// asks every installed ToolSource for its Tools at the start of each Turn and
// keeps that set for the whole Turn, so a Tool the Model was shown can always
// be resolved when the Model calls it.
//
// Tools returned by a ToolSource are qualified under the root namespace like
// Tools installed with WithTools, and cannot take a name WithTools refuses.
//
// Tools takes the ctx of the Run (or of NewSession, or of the inspection) and
// must honor it. When it fails, panics or returns a bad Tool (see Tool), the
// Session keeps the last set it had from every ToolSource, as one source, and
// stores an ExtensionFailed Event with Stage "toolsource", as it does for a
// ToolSet that fails; the Run goes on. NewSession, which has no earlier set,
// fails instead. A ctx that ended is the caller's, and ends the Run.
type ToolSource interface {
	Tools(ctx context.Context) ([]Tool, error)
}

// ToolSearcher ranks the Tools a Session may still load against a query. A team
// plugs in its own search, such as one over embeddings, with WithToolSearcher.
// Gotato hands it one query and the specs of those Tools (the ID of each is
// its qualified ID, and none is above the Effect cap, switched off or loaded
// already), and loads the first three IDs it returns and lists the next five.
// An ID that is not among tools is ignored.
// [EXTENSION] a team plugs in its own search; the built-in BM25 is the default.
type ToolSearcher interface {
	Search(ctx context.Context, query string, tools []ToolSpec) ([]string, error)
}

// ContextBuilder decides what the Model sees now. It receives a read-only
// snapshot of the committed Transcript and returns the layout for this Turn.
// The Session applies ContextTransformer and MessageConverter Extensions to the
// builder's Messages afterwards, so a builder is the primary strategy and
// Extensions remain post-processing.
// [EXTENSION] a host replaces how the Model's view is built from the Transcript; the Session's own builder is the default.
type ContextBuilder interface {
	Build(context.Context, ContextSnapshot) (ModelContext, error)
}

// Transcript is the committed history a Session runs against: it is the
// Session's Record of what happened. The Session appends every committed
// Message to it and reads it back when it builds the next Context.
//
// The Session goroutine is the only writer while a Run is in flight. A
// Transcript may be shared between successive Runs and between Sessions, but it
// must not be mutated concurrently with a Run that is using it.
//
// Messages returns the committed Messages in order. The Session treats the
// returned slice as read-only and never mutates it. Len reports the committed
// Message count without materializing the history, so a Session can enforce its
// Message bound without copying.
//
// Capabilities says what else the Transcript can do. It is a method every
// Transcript has, not a set of interfaces found by assertion, so a wrapper that
// forgets one is not a Session that quietly stores less: an embedding wrapper
// forwards it, and any other writes the declaration in code.
type Transcript interface {
	Len() int
	Messages() []Message
	Append(Message) error
	Capabilities() Capabilities
}

// Journal is what a Transcript declares in Capabilities when it keeps the
// Session's stored Events, numbered, as the Entries of its Record. The Session calls
// Write under its write lock, which numbers the Events in order, so Writes do
// not overlap, but from any goroutine: the Session's own at the end of each
// step, after the step's Messages are committed through Append, and the
// goroutine of a Steer, a Notice or an Abort for an Event of its own. When a
// step's write fails, the Run fails
// with its error, and the Events of the step are not sent. record.Record and
// store.Writer implement it; a Session whose Transcript declares no Journal
// numbers its Events in memory.
//
// Write is called under the Session's write-ordering lock, which numbers the
// Events and sends them in one order, so it must not call back into the
// Session (Subscribe, Prompt, Abort or any other method). A panic in it fails
// the Run.
// [EXTENSION] a store other than record.Record plugs in here; no Gotato package implements it besides session.
type Journal interface {
	// Write keeps events as the next Entries, in order, and returns every
	// Event it wrote with its Number: the Events it was given, and any that
	// the Record had queued before them, such as a metadata change. An
	// Event that was not written is not returned.
	//
	// Write may be called with a context that is already done: the Run's
	// last writes (run_ended, the closing results, abort_requested) are
	// made under a context detached from the caller's cancellation and
	// bounded by a timeout, so a Journal must still write then.
	Write(ctx context.Context, events []Event) ([]Event, error)
}

// EventSource reads stored Events again by number. A subscriber that falls too
// far behind is no longer buffered in memory: it catches up from its Feed's
// source, because the Record only grows. store.Writer is the source of a
// Session that has a store.
// [EXTENSION] a Feed catches a slow subscriber up from this source; store.Writer is the one implementation in the repository.
type EventSource interface {
	// EventsAfter returns the stored Events whose Number is greater than
	// after, in order. limit is a hint for how many the caller reads at once:
	// a source may return fewer, none when it has no more, or all it has.
	EventsAfter(ctx context.Context, after uint64, limit int) ([]Event, error)
}

// LoadedToolSource is what a Transcript declares in Capabilities.Loaded: the
// qualified IDs of the catalog Tools the Model loaded in earlier Runs of the
// Session, in the order it loaded them, with a compaction's unloads applied.
// NewSession loads those Tools again, so every instance that loads the Session
// from the same Record offers the same Tools; a record.Record implements it. An ID that no
// installed ToolSet carries any more stays unloaded.
type LoadedToolSource interface {
	LoadedTools() []string
}

// ReadBack makes the originals Gotato moved out of the Context readable
// again: a ToolSource that offers the tools that read a spilled Tool Result
// and a closed Segment back, and the one owner of the page size.
//
// PageBytes is the most one page holds, in bytes. It is the line past which a
// Tool Result is spilled, the size of a page of every read tool, and what the
// preview counts its pages by, so the three cannot disagree. The Session asks
// it once, in NewSession, and refuses a value below 1.
// record.ReadBack is the default.
// [EXTENSION] a host replaces where originals are read from, how a page is cut and how a read is worded.
type ReadBack interface {
	ToolSource
	PageBytes() int
}

// ModelContext is what the Model sees for one Turn, laid out for prompt
// caching: the most static content first, the history last.
//
//	SystemInstructions + System  →  system prompt      (stable across Runs)
//	tools                        →  tool definitions   (stable across Turns)
//	Messages                     →  history            (append-only prefix)
//
// It is a projection built from the Transcript by a ContextBuilder; nothing
// in it is committed back.
type ModelContext struct {
	SystemInstructions string         `json:"system_instructions,omitempty"`
	System             []ContextBlock `json:"system,omitempty"`
	Messages           []Message      `json:"messages"`
	// Metadata describes how the Context was built so the decision can be
	// inspected. Builders set at least "strategy", "source_messages",
	// "selected_messages", and "dropped_messages".
	Metadata map[string]string `json:"metadata,omitempty"`
}

// ContextSnapshot is the read-only view a ContextTransformer receives. It
// carries copies: an Extension cannot mutate committed history through it.
type ContextSnapshot struct {
	SessionID          SessionID
	RunID              RunID
	Turn               TurnNumber
	SystemInstructions string
	Messages           []Message
}

// ToolSetSpec identifies a ToolSet. The name must be stable and unique.
type ToolSetSpec struct {
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Metadata    map[string]string `json:"metadata,omitempty"`
}

// Capabilities is what a Transcript declares it can do. The zero value is a
// Transcript that stores nothing: a Session over it numbers its Events in
// memory, keeps none, and commits a large Tool Result whole.
//
// A Session over a Transcript that keeps its Events needs the parts that go with
// them, so NewSession refuses a Capabilities that sets Durable without Journal,
// Events and Loaded: a Session that stores must be able to number, read back and
// restore what it stores.
type Capabilities struct {
	// ID is the Session's ID when not empty, as a record.Record's is; the
	// Session generates one otherwise.
	ID string
	// Journal keeps the Session's Events, numbered, as the Entries of its
	// Record. Nil means the Session numbers them in memory and stores none.
	Journal Journal
	// Durable says the Events the Journal keeps are stored, so they survive
	// the process, and a Session writes the parts of a streaming reply, which
	// exist so that a crash loses at most the last of them. It may change
	// during the Transcript's life: a record.Record is not durable until it is
	// stored.
	Durable bool
	// Spill says the Journal keeps the Entries it writes, so the body of a
	// spilled Tool Result can be read back. A Session spills only over a
	// Transcript that declares it.
	Spill bool
	// Events lets a Subscription that fell behind catch up from the Record.
	Events EventSource
	// Loaded restores the Tools a Run loaded.
	Loaded LoadedToolSource
}

// ContextBlock is one tagged piece of prompt content. It renders as
//
//	<tag attr="value">text</tag>
//
// or as bare text when Tag is empty. XML tags mark boundaries and provenance;
// the text inside is whatever the content is: markdown for prose, JSON for
// structured data.
type ContextBlock struct {
	Tag   string            `json:"tag,omitempty"`
	Attrs map[string]string `json:"attrs,omitempty"`
	Text  string            `json:"text"`
}

// TurnSnapshot is the read-only view a TurnStopper receives after turn_end.
// Assistant.StopReason is why the Model stopped, StopReasonMaxTokens for a reply
// the output limit cut off. StopReason is why the Turn stopped.
type TurnSnapshot struct {
	SessionID   SessionID
	RunID       RunID
	Turn        TurnNumber
	Assistant   Message
	ToolResults []ToolResult
	StopReason  StopReason
}

// PreToolDecision blocks a Tool before its executor runs. A blocked use keeps
// its identity and settles with Executed false.
type PreToolDecision struct {
	Block  bool
	Reason string
	// Result optionally replaces the blocked outcome. Core forces its
	// identity, status, and Executed truth, and clears its Spilled and
	// LoadedTools.
	Result *ToolResult
}

// StopDecision ends the Run after the current Turn. The Turn is preserved.
type StopDecision struct {
	Stop   bool
	Reason string
}

// ContextTransformer selects, adds, prunes, or compacts the context sent to
// the Model. Its output is not stored as the Core transcript.
type ContextTransformer interface {
	Transform(context.Context, ContextSnapshot) ([]Message, error)
}

// MessageConverter adapts committed Messages into the shape one Model
// expects. Converters run in installation order and preserve roles and Tool
// identity unless a provider representation change is explicit.
type MessageConverter interface {
	Convert(context.Context, []Message) ([]Message, error)
}

// PreToolUse runs after complete assembly, resolution, and Schema validation.
// Components run in installation order until one blocks or fails.
type PreToolUse interface {
	Before(context.Context, ToolUse) (PreToolDecision, error)
}

// PostToolUse runs in reverse installation order over executed, blocked,
// failed, and canceled outcomes. Whatever it returns, Core keeps the fields it
// owns as they were: CallID, Executed, Spilled and LoadedTools.
type PostToolUse interface {
	After(context.Context, ToolResult) (ToolResult, error)
}

// TurnStopper runs after turn_end and before continuation selection.
type TurnStopper interface {
	Stop(context.Context, TurnSnapshot) (StopDecision, error)
}

// TurnPreparer is an Extension stage that runs inside the Session goroutine
// before every model call, with no Tool call open: before the first call of a
// Run, before each call after a Tool batch, and once more when a call was
// refused as too long (PendingTurn.Overflow). It is the one safe point to
// rewrite the Transcript, for example to compact a Session that has grown past
// its window, because no Turn is using it. The policy (when to rewrite) stays
// with the preparer; the hook only gives it the chance.
//
// A preparer that rewrote the Transcript returns TurnPrepared{Changed: true},
// and the Loop builds the request again from it. An error ends the Run; one
// that is a *RuntimeError ends it with that code, any other ends it
// with CodeExtensionFailure.
// [EXTENSION] a host rewrites the Transcript before a Turn builds its request; record.AutoCompactor is the one in the repository.
type TurnPreparer interface {
	PrepareTurn(context.Context, PendingTurn) (TurnPrepared, error)
}

// AdvisoryExtension marks an Extension whose failure is recorded rather than
// settling the owning Run. Extensions are blocking by default.
type AdvisoryExtension interface {
	Advisory() bool
}

// PendingTurn is what a TurnPreparer is given about the model call that is
// about to be made.
type PendingTurn struct {
	SessionID SessionID
	RunID     RunID
	Turn      TurnNumber
	// Transcript is the Session's Transcript. A preparer may rewrite it, and
	// must say so in TurnPrepared.
	Transcript Transcript
	// RunStart is how many Messages the Transcript held when the Run began:
	// the Run's own Messages follow them. A rewrite changes the Transcript,
	// so afterwards the Run's Messages are found by Message.RunID.
	RunStart int
	// Request is the request about to be sent, built from the Transcript as it
	// stands. On an overflow retry it is the request the Model refused.
	Request ModelRequest
	// Overflow is true when the Model refused Request as longer than its
	// window before any output, and this is the one chance to shorten it. A
	// preparer that cannot returns Changed false, and the Run ends with
	// CodeContextOverflow.
	Overflow bool
	// Refusal is the error the Model refused Request with, when Overflow is
	// true, so a preparer can read what the refusal names, such as the limit
	// of the request (an error method `ContextLimit() int` says it in
	// tokens, as model.Error does when the provider's message names one).
	Refusal error
	// Flush writes the Events the Run has staged, so a preparer that appends
	// to the Transcript's store writes after them and not before.
	Flush func(context.Context) error
}

// TurnPrepared is the result of PrepareTurn.
type TurnPrepared struct {
	// Changed says the preparer rewrote the Transcript, so the Loop builds
	// the request again before it calls the Model.
	Changed bool
}
