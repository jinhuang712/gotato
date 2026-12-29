package core

import (
	"encoding/json"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// Event is something that happened to a Session or an Instance, as a value of
// its own type, named for what happened: RunStarted, ToolEnded,
// SessionClaimed. A caller switches on the type and reads fields the
// compiler checks:
//
//	switch e := event.(type) {
//	case core.RunStarted:
//	case core.TextDelta:
//		fmt.Print(e.Text)
//	case core.RunEnded:
//		fmt.Println(e.Status)
//	}
//
// Every type carries a Header. In JSON an Event is one flat object whose
// "kind" names its type; MarshalEvent and UnmarshalEvent convert it, and an
// unknown kind comes back as an UnknownEvent, so a consumer tolerates kinds
// that a later version adds.
//
// Event is sealed: its unexported method comes from Header, so a type in any
// package is an Event by embedding Header and stating its Kind and its Class,
// and no other way. A type of another package needs no MarshalJSON:
// MarshalEvent writes its kind with its fields, and UnmarshalEvent reads it back
// as an UnknownEvent. Subscription, which a test double or a service may
// implement, stays open.
type Event interface {
	// Kind names the Event's type, such as "run_started".
	Kind() EventKind
	// Class says where an Event of this type lives: stored in the Record, only
	// sent, or an Instance Event. Every type states its own, so a type of
	// another package does too.
	Class() EventClass
	// Head returns the Event's Header.
	Head() Header
	isEvent()
}

// EventKind names the type of an Event, in its JSON "kind".
type EventKind string

// EventClass says where an Event lives.
type EventClass string

const (
	// EventClassStored Events are Entries of the Session's Record. Their Number is
	// the Entry's position, so every Instance reads the same number.
	EventClassStored EventClass = "stored"
	// EventClassDelta Events are sent and never stored: text, reasoning and tool
	// progress. What they carry ends up whole in a Message or a Tool Result.
	EventClassDelta EventClass = "delta"
	// EventClassInstance Events happen where no Record can take them, because the
	// Instance holds no Claim on the Session. They go only to that Instance's
	// subscribers, and carry no number.
	EventClassInstance EventClass = "instance"
)

// ---- reasons ----------------------------------------------------------------

// DropWhy says why a message that waited was dropped.
type DropWhy string

// The reasons of a MessageDropped.
const (
	// DropWhyRunEnded means the Run ended before it took the message.
	DropWhyRunEnded DropWhy = "run_ended"
	// DropWhyCommitFailed means the Run took the message and could not commit it.
	DropWhyCommitFailed DropWhy = "commit_failed"
	// DropWhyRunFailed means the Run that was to start with the message failed
	// before its live Session took it.
	DropWhyRunFailed DropWhy = "run_failed"
	// DropWhyQueueFull means the queue of the following Run had no room for the
	// message.
	DropWhyQueueFull DropWhy = "queue_full"
	// DropWhySessionClosed means the Session closed while the message waited.
	DropWhySessionClosed DropWhy = "session_closed"
	// DropWhyDraining means the Instance was shutting down.
	DropWhyDraining DropWhy = "draining"
	// DropWhyWriterFailed means the Writer could no longer write.
	DropWhyWriterFailed DropWhy = "writer_failed"
	// DropWhyWriterGone means the Writer that queued the message died, and the
	// Instance that took the Session over writes the drop.
	DropWhyWriterGone DropWhy = "writer_gone"
	// DropWhyRewound means the Session went back to before the message.
	DropWhyRewound DropWhy = "rewound"
	// DropWhyForked means a copy of the Session starts without the message.
	DropWhyForked DropWhy = "forked"
	// DropWhyWithdrawn means the caller took the message back.
	DropWhyWithdrawn DropWhy = "withdrawn"
)

// RejectWhy says why a message was refused where it arrived.
type RejectWhy string

// The reasons of a MessageRejected.
const (
	// RejectWhyQueueFull means the queue of its kind was full.
	RejectWhyQueueFull RejectWhy = "queue_full"
	// RejectWhyTooLarge means the message is over Limits.MaxMessageBytes.
	RejectWhyTooLarge RejectWhy = "too_large"
)

// UnloadWhy says why a Session left the memory of an Instance.
type UnloadWhy string

// The reasons of a SessionUnloaded.
const (
	// UnloadWhyClose means the live Session, which owned its Feed, was closed.
	UnloadWhyClose UnloadWhy = "close"
	// UnloadWhyTTL means the warm copy reached the end of its time in memory.
	UnloadWhyTTL UnloadWhy = "ttl"
	// UnloadWhyEvicted means the warm copy made room for another Session.
	UnloadWhyEvicted UnloadWhy = "evicted"
	// UnloadWhyTakenOver means another Instance wrote the Record or deleted it,
	// so the copy was out of date.
	UnloadWhyTakenOver UnloadWhy = "taken_over"
	// UnloadWhyDeleted means this Instance deleted the Session.
	UnloadWhyDeleted UnloadWhy = "deleted"
	// UnloadWhyDrain means the Instance was shutting down.
	UnloadWhyDrain UnloadWhy = "drain"
	// UnloadWhyClosed means the Runner was closed.
	UnloadWhyClosed UnloadWhy = "closed"
	// UnloadWhyFailed means a write of the copy failed.
	UnloadWhyFailed UnloadWhy = "failed"
	// UnloadWhyLivenessLapsed means this Instance could not show its Liveness row.
	UnloadWhyLivenessLapsed UnloadWhy = "liveness_lapsed"
)

// ClaimWhy says why an Instance claimed a Session.
type ClaimWhy string

const (
	// ClaimWhyNewSession means the Instance created the Session.
	ClaimWhyNewSession ClaimWhy = "new_session"
	// ClaimWhyIdle means the Session was idle, released by its last Writer.
	ClaimWhyIdle ClaimWhy = "idle"
	// ClaimWhyWriterGone means its Writer's Liveness row was no longer alive.
	ClaimWhyWriterGone ClaimWhy = "writer_gone"
	// ClaimWhyWaited means the Instance waited for its Writer to finish first.
	ClaimWhyWaited ClaimWhy = "waited"
)

// CompactionWhy says why a compaction ran.
type CompactionWhy string

// The reasons a compaction ran. The ones with a comment are not obvious from
// the name.
const (
	CompactionWhyOnDemand CompactionWhy = "on_demand"
	// CompactionWhyPastCeiling means the Context was past the ceiling in
	// tokens, or held half the bytes of Limits.MaxTranscriptBytes.
	CompactionWhyPastCeiling CompactionWhy = "past_ceiling"
	// CompactionWhyPastSoftCeiling means a Run ended, or started, with the
	// Context past the soft ceiling, a size that costs more and does not fail.
	CompactionWhyPastSoftCeiling CompactionWhy = "past_soft_ceiling"
	CompactionWhyBeforeUnload    CompactionWhy = "before_unload"
	// CompactionWhyBeforeCacheExpires means the Session was idle, and was
	// compacted shortly before the provider's prompt cache expired.
	CompactionWhyBeforeCacheExpires CompactionWhy = "before_cache_expires"
	// CompactionWhyOverflow means the provider refused a request as too long.
	CompactionWhyOverflow CompactionWhy = "overflow"
	// CompactionWhyPastBudget means the Segments together passed their budget, and
	// the oldest were merged with no Segment closed.
	CompactionWhyPastBudget CompactionWhy = "past_budget"
)

// MessageSource says where a user Message came from.
type MessageSource string

// The sources of a user Message: Session.Prompt, Steer, FollowUp, an
// interrupt, or a notice.
const (
	MessageSourcePrompt   MessageSource = "prompt"
	MessageSourceSteer    MessageSource = "steer"
	MessageSourceFollowUp MessageSource = "follow_up"
	// MessageSourceInterrupt is a Message that cut the model call in flight short
	// and started the next Turn of the same Run.
	MessageSourceInterrupt MessageSource = "interrupt"
	// MessageSourceNotice is a notice: in message_dropped and
	// message_rejected it says what kind of message was dropped or refused.
	MessageSourceNotice MessageSource = "notice"
)

// Compaction records one replacement of a Message prefix by a summary, so an
// application can always tell what was compacted and what replaced it.
type Compaction struct {
	At               time.Time        `json:"at"`
	ReplacedMessages int              `json:"replaced_messages"`
	FromMessageID    models.MessageID `json:"from_message_id,omitempty"`
	ToMessageID      models.MessageID `json:"to_message_id,omitempty"`
	// Recap names what wrote the Recap, or "none" when the Segment has none.
	Recap string `json:"recap"`
	// RecapError says why a Recap that was asked for is missing: the code of
	// the failure (a model_failure, a context_overflow, a deadline_exceeded, a
	// model_protocol_failure for a reply that is not a Recap), or "empty_recap"
	// when the writer returned no text. It is empty when Recap names a writer,
	// and when there is no writer at all ("none" without an error).
	RecapError string `json:"recap_error,omitempty"`
	// RecapErrorText is the failure's Message when a Recap failed, such as
	// what a provider answered when it refused the request. It is empty for
	// failures with no public message (such as empty_recap or a canceled call).
	RecapErrorText string `json:"recap_error_text,omitempty"`
	BytesBefore    int    `json:"bytes_before"`
	BytesAfter     int    `json:"bytes_after"`
	// Segment is the number of the Segment the compaction closed, or 0 for
	// a compaction that closed none. For a merge it is the merged Segment's
	// number.
	Segment int `json:"segment,omitempty"`
	// Merged lists the numbers of the Segments a merge replaced with one
	// merged Segment, oldest first. It is empty for a compaction that closed
	// a Segment.
	Merged []int `json:"merged,omitempty"`
	// TokensBefore and TokensAfter are estimates of the Context's Messages
	// before and after (scaled by TokenRate when measured), and CeilingTokens
	// and SoftCeilingTokens are the hard and soft ceilings in force, or 0 for
	// none.
	TokensBefore      int `json:"tokens_before,omitempty"`
	TokensAfter       int `json:"tokens_after,omitempty"`
	CeilingTokens     int `json:"ceiling_tokens,omitempty"`
	SoftCeilingTokens int `json:"soft_ceiling_tokens,omitempty"`
	// SuggestedBudgetTokens is the Recap's accepted target for all Segments
	// in provider tokens, or zero when the policy alone sized this close.
	SuggestedBudgetTokens int `json:"suggested_budget_tokens,omitempty"`
	// TokenRate is how many tokens the provider counted for one estimated
	// token (bytes over 4) when this compaction ran, 0 when unknown.
	TokenRate float64 `json:"token_rate,omitempty"`
	// ElapsedMS is how long this compaction took in milliseconds, from
	// compaction_started to its Checkpoint. RecapElapsedMS is the portion spent
	// in the Recap writer call, in milliseconds (0 when no Recap writer ran).
	ElapsedMS      float64 `json:"elapsed_ms,omitempty"`
	RecapElapsedMS float64 `json:"recap_elapsed_ms,omitempty"`
	// RecapUsage is what the model call that wrote the Recap used.
	RecapUsage *models.Usage `json:"recap_usage,omitempty"`
}

// ForkedFrom names the Session a new Session was forked from, and the
// position of its Record the fork branches at.
type ForkedFrom struct {
	SessionID models.SessionID `json:"session_id"`
	Number    uint64           `json:"number"`
}

// ToolOutcome is how one Tool call of a Turn ended.
type ToolOutcome struct {
	ToolID   string                  `json:"tool_id"`
	CallID   models.ToolCallID       `json:"call_id"`
	Status   models.ToolResultStatus `json:"status"`
	Executed bool                    `json:"executed"`
}

// ---- Runs and replies -------------------------------------------------------

// RunStarted is published when a Run starts. RequestID is the caller's
// identifier of the request that started the Run (withRequestID), absent when
// it gave none.
type RunStarted struct {
	Header

	RequestID string `json:"request_id,omitempty"`
}

// RunEnded is published when a Run settles, with its status, its cause and its
// stop reason. It does not carry the final text, which can be long: read it
// from the Run's result (host.RunResponse.FinalText), or from the
// Transcript.
type RunEnded struct {
	Header

	Status RunStatus `json:"status"`
	// Cause is the error code that ended a Run that did not complete.
	Cause models.ErrorCode `json:"cause,omitempty"`
	// Error is that error's Message, the text a client may read: what a
	// provider answered when it refused the request, for one.
	Error string `json:"error,omitempty"`
	// StoppedByExtension is set when a TurnStopper ended the Run; StopReason
	// is the reason it gave.
	StoppedByExtension bool         `json:"stopped_by_extension,omitempty"`
	StopReason         string       `json:"stop_reason,omitempty"`
	Turns              uint32       `json:"turns"`
	ToolCalls          uint32       `json:"tool_calls"`
	Usage              models.Usage `json:"usage"`
	ElapsedMS          float64      `json:"elapsed_ms"`
	TextBytes          uint64       `json:"text_bytes,omitempty"`
	ReasoningBytes     uint64       `json:"reasoning_bytes,omitempty"`
}

// TurnStarted is published when a Turn starts.
type TurnStarted struct{ Header }

// TurnEnded is published when a Turn ends, also when its Run fails in it: only
// the Turn of an Instance that is gone has none. StopReason is that of its
// reply, tool_calls when the reply asked for Tools, and cut_off when no reply
// came. Tools are the calls whose result was committed. Usage is what all its
// model requests used together: a Turn whose request was sent again counts the
// replies that were replaced, also one that left no reply_cut_off. What one
// request used is the Usage of its reply.
type TurnEnded struct {
	Header

	StopReason     models.StopReason `json:"stop_reason"`
	Usage          models.Usage      `json:"usage"`
	ElapsedMS      float64           `json:"elapsed_ms"`
	TextBytes      uint64            `json:"text_bytes"`
	ReasoningBytes uint64            `json:"reasoning_bytes"`
	ToolCalls      int               `json:"tool_calls"`
	Tools          []ToolOutcome     `json:"tools,omitempty"`
}

// ContextBuilt is published when a Turn's Context is built, with its prefix
// hash and sizes.
type ContextBuilt struct {
	Header

	Strategy         string `json:"strategy,omitempty"`
	Messages         int    `json:"messages"`
	SourceMessages   int    `json:"source_messages"`
	SelectedMessages int    `json:"selected_messages"`
	PrefixHash       string `json:"prefix_hash"`
	PrefixMessages   int    `json:"prefix_messages"`
	SystemBytes      int    `json:"system_bytes"`
	Tools            int    `json:"tools"`
	// Parts is the request part by part, each with its estimate in tokens
	// (ContextPart).
	Parts    []ContextPart     `json:"parts,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
}

// ReplyStarted is published when the model's reply starts. It is stored before
// the Model is called, so a Writer that can no longer write keeps the Model
// from being called. A reply ends at the first of reply_ended, reply_cut_off,
// compaction_started, the Turn's next reply_started, turn_ended or run_ended:
// a call that fails or is refused before any output has no reply_ended of its
// own.
type ReplyStarted struct {
	Header

	MessageID models.MessageID `json:"message_id"`
}

// ReplyEnded is published when the model's reply ends, with the Message it
// committed, the model that answered and why it stopped.
type ReplyEnded struct {
	Header

	Message    models.Message    `json:"message"`
	Model      string            `json:"model,omitempty"`
	StopReason models.StopReason `json:"stop_reason"`
	ToolCalls  int               `json:"tool_calls"`
}

// TextDelta is published for a piece of the reply's text. A delta is sent and
// never stored.
type TextDelta struct {
	Header

	MessageID models.MessageID `json:"message_id"`
	Text      string           `json:"text"`
	// Phase is what the text is to the person, when the provider says it: a
	// word on the way or the answer. Text with none is commentary once a
	// ToolCallOpened follows it, and models.Message.PhaseOf says what it was
	// once the reply ended. A delta with a Phase and no Text gives the phase of
	// the text before it.
	Phase models.TextPhase `json:"phase,omitempty"`
	// AfterCalls is how many Tool calls the model had made in the reply before
	// this piece, as in models.ContentPart.
	AfterCalls int `json:"after_calls,omitempty"`
}

// ReasoningDelta is published for a piece of the reply's reasoning. One with
// the phase models.TextPhaseCommentary is a note the model wrote for the
// person, which its provider keeps with the reasoning.
type ReasoningDelta struct {
	Header

	MessageID models.MessageID `json:"message_id"`
	Text      string           `json:"text"`
	Phase     models.TextPhase `json:"phase,omitempty"`
	// AfterCalls is that of TextDelta.
	AfterCalls int `json:"after_calls,omitempty"`
}

// ToolCallOpened is published when the model begins to write a Tool call, whose
// arguments can take it a while. ToolStarted follows once the reply ended and
// the Tool runs. It is sent and never stored, and a Model may leave it out.
type ToolCallOpened struct {
	Header

	MessageID models.MessageID  `json:"message_id"`
	CallID    models.ToolCallID `json:"call_id"`
	ToolID    string            `json:"tool_id"`
}

// ReplyCutOff is published when the reply's stream breaks, and the text so far
// is kept as a Cut-off reply, whose Usage is what that one request used. Cause
// is the code the model call ended with. A reply_cut_off notice follows it when
// the model is to read the reply, and none does when the same request is sent
// again.
type ReplyCutOff struct {
	Header

	Message models.Message   `json:"message"`
	Cause   models.ErrorCode `json:"cause,omitempty"`
}

// ReplyPartKept is published with the text and reasoning a streaming reply has
// produced since the previous part, kept in the Record every second or few KiB
// so that a crash loses at most the last part. Phase and AfterCalls are those of
// its deltas: a part ends where the phase changes and where the model made a call.
type ReplyPartKept struct {
	Header

	MessageID  models.MessageID `json:"message_id"`
	Text       string           `json:"text,omitempty"`
	Reasoning  string           `json:"reasoning,omitempty"`
	Phase      models.TextPhase `json:"phase,omitempty"`
	AfterCalls int              `json:"after_calls,omitempty"`
}

// ModelRetried is published when the model bridge or the Loop calls the model
// again. One for the Recap of a compaction names no Run, like the other Events
// of that compaction.
type ModelRetried struct {
	Header

	Attempt int     `json:"attempt"`
	WaitMS  float64 `json:"wait_ms"`
	Error   string  `json:"error,omitempty"`
}

// ---- Tools ------------------------------------------------------------------

// ToolStarted is published when a Tool starts. It is stored before the Tool
// runs, so a call that started is known to have started.
type ToolStarted struct {
	Header

	MessageID models.MessageID  `json:"message_id,omitempty"`
	CallID    models.ToolCallID `json:"call_id"`
	ToolID    string            `json:"tool_id"`
}

// ToolEnded is published when a Tool ends, with its status and how long it ran.
type ToolEnded struct {
	Header

	CallID models.ToolCallID       `json:"call_id"`
	ToolID string                  `json:"tool_id"`
	Status models.ToolResultStatus `json:"status"`
	// Code is the Code of the Tool Result when the call failed; see ToolResult.
	Code      models.ErrorCode `json:"code,omitempty"`
	Executed  bool             `json:"executed"`
	ElapsedMS float64          `json:"elapsed_ms"`
}

// ToolProgress is published when a Tool reports its own progress. It is sent
// and never stored.
type ToolProgress struct {
	Header

	CallID models.ToolCallID `json:"call_id"`
	Text   string            `json:"text"`
}

// ToolResultCommitted is published when a Tool Result enters the Transcript, in
// the order the model asked.
type ToolResultCommitted struct {
	Header

	Message models.Message          `json:"message"`
	CallID  models.ToolCallID       `json:"call_id"`
	Status  models.ToolResultStatus `json:"status"`
}

// ToolResultSpilled is published when a Tool Result over one page is stored in
// full, as an Entry of its own, before the Tool Result Message that holds its
// preview and its ref is committed. It is a log entry: a load never reads it,
// and read_result reads its Body when the model asks. Subscribers, and the
// Events a Record retains, get it without the Body, whose size stays in Bytes.
type ToolResultSpilled struct {
	Header

	CallID models.ToolCallID `json:"call_id"`
	ToolID string            `json:"tool_id"`
	// Bytes is the size of the body, in bytes of text.
	Bytes int `json:"bytes"`
	// Body is the text of the Tool Result, whole. The text Parts of a result
	// are joined with a line break.
	Body string `json:"body,omitempty"`
}

// withoutBody returns the Event as subscribers and the retained window see it:
// a ToolResultSpilled without its Body. Any other Event is returned as it is.
func withoutBody(event Event) Event {
	if spilled, ok := event.(ToolResultSpilled); ok {
		spilled.Body = ""
		return spilled
	}
	return event
}

// ---- Messages into a Session ------------------------------------------------

// MessageQueued is published when a Steer, FollowUp or Interrupt waits for its
// point in the Run. It holds the whole Message, so whoever reads the Events
// knows what waits, and what was lost when it is dropped. RequestID is the
// caller's identifier of the request that sent it to a host, absent when none
// was given.
type MessageQueued struct {
	Header

	Message   models.Message `json:"message"`
	Source    MessageSource  `json:"source"`
	RequestID string         `json:"request_id,omitempty"`
}

// MessageCommitted is published when a user Message enters the Transcript, with
// where it came from: the prompt, a Steer, a FollowUp or an Interrupt.
type MessageCommitted struct {
	Header

	Message models.Message `json:"message"`
	Source  MessageSource  `json:"source"`
}

// NoticeQueued is published when a notice from a service or an extension waits
// for the next model call. It holds the whole Message, so the next Run on any
// Instance can queue the notice again from the Event.
type NoticeQueued struct {
	Header

	Message models.Message `json:"message"`
}

// NoticeCommitted is published when a notice enters the Transcript, right
// before a model call. Queued is the number of the notice_queued it came from.
// It is absent for a notice that never waited, as those of Gotato's own but
// time_away; its cause is in Message.Notice.CausedBy.
type NoticeCommitted struct {
	Header

	Message models.Message `json:"message"`
	Queued  uint64         `json:"queued,omitempty"`
}

// MessageDropped is published when a waiting message is dropped, with why (see
// DropWhy). No Run will take it.
type MessageDropped struct {
	Header

	MessageID models.MessageID `json:"message_id"`
	Source    MessageSource    `json:"source"`
	Why       DropWhy          `json:"why"`
}

// MessageRejected is published when a message is refused, with why (see
// RejectWhy): it never waited. RequestID is as in MessageQueued.
type MessageRejected struct {
	Header

	MessageID models.MessageID `json:"message_id"`
	Source    MessageSource    `json:"source"`
	Why       RejectWhy        `json:"why"`
	RequestID string           `json:"request_id,omitempty"`
}

// AbortRequested is published when an Abort arrives. The Run's RunEnded
// follows, and the time between the two is how long the Abort took.
type AbortRequested struct{ Header }

// ---- Claims -----------------------------------------------------------------

// SessionClaimed is published when an Instance claims the Session, with why,
// and which Instance held it before. A Writer that opens a Session it holds
// already writes it again, with the same Epoch.
type SessionClaimed struct {
	Header

	Instance string   `json:"instance"`
	Epoch    uint64   `json:"epoch"`
	Why      ClaimWhy `json:"why"`
	From     string   `json:"from,omitempty"`
}

// SessionReleased is published when the Writer lets the Session go.
type SessionReleased struct {
	Header

	Instance string `json:"instance"`
	Epoch    uint64 `json:"epoch"`
}

// ---- The Session ------------------------------------------------------------

// SessionCreated is published when a Session is created, with the Messages and
// metadata its Record starts with. It is the first Entry of every Record, and a
// Checkpoint.
type SessionCreated struct {
	Header

	CreatedAt time.Time `json:"created_at"`
	// RecordEpoch is the Record's identity as a log. It is chosen when the
	// Record is created and changes only if the Record is deleted and created
	// again under the same ID, so a client that holds a number knows whether
	// the number still means the Event it saw.
	RecordEpoch string            `json:"record_epoch,omitempty"`
	ForkedFrom  *ForkedFrom       `json:"forked_from,omitempty"`
	Messages    []models.Message  `json:"messages,omitempty"`
	Metadata    map[string]string `json:"metadata,omitempty"`
	// Compactions is the compaction history a fork inherits.
	Compactions []Compaction `json:"compactions,omitempty"`
	// Segments are the numbers of the Segments the Context starts with, in
	// order, before Messages: a fork inherits them. Their SegmentClosed
	// Events follow this one.
	Segments []int `json:"segments,omitempty"`
	// Tail says where Messages were committed, when it is known.
	Tail []MessagePosition `json:"tail,omitempty"`
	// Runs, Usage and LastRunEnd are the Record's totals it starts from: the
	// Runs it counts, its usage and when its last Run ended. A fork inherits
	// the usage alone.
	Runs       int          `json:"runs,omitempty"`
	Usage      models.Usage `json:"usage,omitzero"`
	LastRunEnd time.Time    `json:"last_run_end,omitzero"`
}

// MetadataChanged is published when a setting in the Session's metadata
// changes. An empty Value deletes the key.
type MetadataChanged struct {
	Header

	Key   string `json:"key"`
	Value string `json:"value,omitempty"`
}

// CompactionStarted is published when a compaction starts.
type CompactionStarted struct {
	Header

	Why CompactionWhy `json:"why"`
}

// PendingNotice is a notice that was queued and not yet committed or dropped:
// what a Record keeps of it, so the next Run on any instance can queue it
// again (record.Record.PendingNotices).
type PendingNotice struct {
	Message models.Message `json:"message"`
	// Number is the number of its notice_queued Event.
	Number uint64 `json:"number"`
}

// PendingMessage names a Steer, FollowUp or Interrupt that was queued and not
// yet committed or dropped, so that whoever takes the Session over from a Writer
// that died can drop it. The Message itself is in its MessageQueued Event.
type PendingMessage struct {
	MessageID models.MessageID `json:"message_id"`
	Source    MessageSource    `json:"source"`
	// RunID is the Run that was in flight when it was queued, if any.
	RunID models.RunID `json:"run_id,omitempty"`
}

// CompactionEnded is published when a compaction appends its Checkpoint: the
// Segments by number, the Messages and metadata the Session continues with,
// every compaction so far, the Claim in force, and the totals, pending notices
// and pending messages of the Record, so that a load that starts here needs
// nothing before it.
type CompactionEnded struct {
	Header

	Instance   string            `json:"instance,omitempty"`
	Epoch      uint64            `json:"epoch,omitempty"`
	Why        CompactionWhy     `json:"why"`
	Compaction *Compaction       `json:"compaction,omitempty"`
	History    []Compaction      `json:"history,omitempty"`
	Messages   []models.Message  `json:"messages"`
	Metadata   map[string]string `json:"metadata,omitempty"`
	// Segments are the numbers of the Segments the Context starts with, in
	// order. A load resolves each to the Messages its SegmentClosed Event
	// stored, so the Checkpoint does not copy them.
	Segments []int `json:"segments,omitempty"`
	// Tail says where the Messages the Checkpoint keeps, which follow the
	// Segments, were committed: their IDs, Entry numbers and times.
	Tail []MessagePosition `json:"tail,omitempty"`
	// Runs, Usage and LastRunEnd are the Record's totals so far: the Runs it
	// counts (the one in flight too), its usage and when its last Run ended.
	Runs       int          `json:"runs,omitempty"`
	Usage      models.Usage `json:"usage,omitzero"`
	LastRunEnd time.Time    `json:"last_run_end,omitzero"`
	// Running is the Run in flight when the Checkpoint was written, if any: a
	// compaction between the Turns of a Run writes one.
	Running models.RunID `json:"running,omitempty"`
	// Notices are the notices queued and neither committed nor dropped.
	Notices []PendingNotice `json:"notices,omitempty"`
	// Queued are the user messages queued and neither committed nor dropped, in
	// the order they were queued. An earlier version did not store them, so an
	// Event without any does not say that none waited.
	Queued []PendingMessage `json:"queued,omitempty"`
}

// SessionRewound is published when a Session goes back to where it stood before
// an earlier user Message, or after the Run that one started
// (host.Runner.Rewind). It is a Checkpoint: it holds the Segments by number and
// the Messages the Context held then, so a load that starts here needs nothing
// before it.
//
// The Events numbered after Kept, up to this one, are left behind: they stay
// in the Record, and the history goes from Kept to this Event.
type SessionRewound struct {
	Header

	Instance string `json:"instance,omitempty"`
	Epoch    uint64 `json:"epoch,omitempty"`
	// Before is the user Message the Session went back to. It is left behind
	// too, with the Run it started. After is the one whose Run the Session
	// went back to the end of, which is kept. One of the two is set.
	Before models.MessageID `json:"before,omitempty"`
	After  models.MessageID `json:"after,omitempty"`
	// Kept is the number of the last Event that is still part of the history.
	Kept uint64 `json:"kept"`
	// Messages, Segments, Tail, Notices and LastRunEnd are as they were at
	// Kept: the Messages the model is sent, after the Segments; where they were
	// committed; the notices that waited for the Run left behind; and when the
	// Run before it ended.
	Messages   []models.Message  `json:"messages,omitempty"`
	Segments   []int             `json:"segments,omitempty"`
	Tail       []MessagePosition `json:"tail,omitempty"`
	Notices    []PendingNotice   `json:"notices,omitempty"`
	LastRunEnd time.Time         `json:"last_run_end,omitzero"`
	// Metadata, History, Runs and Usage are as they are now, with what was
	// left behind counted: it happened, and it was paid for. So is Queued, which
	// is as in CompactionEnded: the messages still wait for the next Run.
	Metadata map[string]string `json:"metadata,omitempty"`
	History  []Compaction      `json:"history,omitempty"`
	Runs     int               `json:"runs,omitempty"`
	Usage    models.Usage      `json:"usage,omitzero"`
	Queued   []PendingMessage  `json:"queued,omitempty"`
}

// SegmentClosed is published when a compaction closes a Segment. It is written
// once, before the Checkpoint (CompactionEnded) that lists its number, and
// holds the Messages that render the Segment, which are never rewritten. The
// Entries it covers stay in the Record.
type SegmentClosed struct {
	Header

	Segment Segment `json:"segment"`
}

// CompactionFailed is published when a compaction fails.
type CompactionFailed struct {
	Header

	Why   CompactionWhy    `json:"why"`
	Cause models.ErrorCode `json:"cause,omitempty"`
	// Error is the failure's Message, the text a client may read: what a
	// provider answered when it refused the request that wrote the Recap,
	// for one. It is empty for a failure that has no Message, such as a
	// canceled compaction, whose Cause says it.
	Error string `json:"error,omitempty"`
	// RecapUsage is what the model call that wrote the Recap used before the
	// compaction failed or was canceled, if the provider reported any.
	RecapUsage *models.Usage `json:"recap_usage,omitempty"`
	// ElapsedMS is how long the failed or canceled compaction ran before
	// ending, in milliseconds, and RecapElapsedMS the part of it that went to
	// the call that wrote the Recap, as in a Compaction.
	ElapsedMS      float64 `json:"elapsed_ms,omitempty"`
	RecapElapsedMS float64 `json:"recap_elapsed_ms,omitempty"`
}

// SessionUnloaded is published when the Session leaves this Instance's memory,
// with why (see UnloadWhy): a live Session that closes, or the Runner's warm
// copy of an idle one. An Instance Event.
type SessionUnloaded struct {
	Header

	Why UnloadWhy `json:"why"`
}

// ---- The store and extensions -----------------------------------------------

// ExtensionFailed is published when an advisory extension fails, and the Run
// goes on: Stage is the stage it failed at, such as "PreToolUse". It is also the
// warning for a ToolSet that did not resolve at the start of a Run, with the
// Stage "toolset:<name>", and for a ToolSource that failed before a model call,
// with the Stage "toolsource": the Run goes on with the Tools it last supplied.
type ExtensionFailed struct {
	Header

	Stage string           `json:"stage"`
	Code  models.ErrorCode `json:"code,omitempty"`
}

// EventsSkipped is published when an Instance's stream falls behind and skips
// Events. Each stored Event names its Session and number, so the subscriber can
// read what it missed from the Record. An Instance Event.
type EventsSkipped struct {
	Header

	Skipped uint64 `json:"skipped"`
}

// UnknownEvent is an Event whose kind this version does not know, kept as its
// JSON so a consumer can pass it on.
type UnknownEvent struct {
	Header

	EventKind EventKind
	Raw       json.RawMessage
}
