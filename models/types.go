package models

import (
	"iter"
	"maps"
	"slices"
	"strings"
)

// SessionID names a Session. It stays the same wherever the Session is loaded.
type SessionID string

// RunID names one Run of a Session.
type RunID string

// TurnNumber counts the Turns of a Run, from 1.
type TurnNumber uint32

// MessageID names a Message in the Transcript.
type MessageID string

// ToolCallID names one Tool call, and the ToolResult that answers it. A Model
// gives each call of a reply another. A Session keeps them apart over all its
// replies: a call whose ID it holds already gets a new one.
type ToolCallID string

// Role says who a Message is from.
type Role string

// The roles of a Message. RoleUser is the user's, RoleAssistant the Model's,
// and RoleToolResult carries the ToolResult of one Tool call.
const (
	RoleUser       Role = "user"
	RoleAssistant  Role = "assistant"
	RoleToolResult Role = "tool_result"
	// RoleNotice is a Message that tells the model a runtime fact the user did
	// not say (see NoticeInfo). It starts no Round and is not the user's.
	RoleNotice Role = "notice"
)

// ContentKind says what a ContentPart holds.
type ContentKind string

// The kinds of ContentPart. Text and reasoning use Text; an image uses Data and
// MIMEType; JSON uses Text as the JSON document.
const (
	ContentKindText      ContentKind = "text"
	ContentKindReasoning ContentKind = "reasoning"
	ContentKindImage     ContentKind = "image"
	ContentKindJSON      ContentKind = "json"
)

// ContentPart is one piece of a Message or a ToolResult: text, reasoning, an
// image or JSON. Text carries the text kinds; Data and MIMEType carry an image.
type ContentPart struct {
	Kind     ContentKind `json:"kind"`
	Text     string      `json:"text,omitempty"`
	Data     []byte      `json:"data,omitempty"`
	MIMEType string      `json:"mime_type,omitempty"`
	// Signature is an opaque provider artifact, for example encrypted
	// reasoning content required when replaying a stateless response API.
	// Core carries it across runtime operations but never interprets it.
	Signature []byte            `json:"signature,omitempty"`
	Metadata  map[string]string `json:"metadata,omitempty"`
	// Phase is the phase the provider gave a Part of a reply, and is empty
	// when it gave none. Message.PhaseOf says what any Part is. A reasoning
	// Part with the phase TextPhaseCommentary is a note the model wrote for
	// the person and the provider takes back as reasoning.
	Phase TextPhase `json:"phase,omitempty"`
	// AfterCalls is how many of its reply's ToolCalls the Model had made when
	// it wrote this Part. Zero is a Part before every call, as in a reply that
	// speaks and then calls. A wire API that keeps the order sends the reply
	// back in it.
	AfterCalls int `json:"after_calls,omitempty"`
}

// TextPhase says what a piece of a reply is to the person who reads it: a word
// on the way, or the answer. It is the same word for every provider; a wire
// API translates its provider's own into it.
type TextPhase string

const (
	// TextPhaseCommentary is what the model tells the person while it works,
	// such as what it found and what it does next.
	TextPhaseCommentary TextPhase = "commentary"
	// TextPhaseAnswer is the answer the model gives when its work is done.
	TextPhaseAnswer TextPhase = "answer"
)

// Message is one entry in the Transcript: user input, an assistant reply, a
// tool result or a notice. Role says which, and the fields that do not fit a
// Role stay empty.
type Message struct {
	ID MessageID `json:"id,omitempty"`
	// RunID is the Run that committed the Message: its prompt, its replies,
	// its tool results and the messages it took in. It is empty for a Message
	// that did not come from a Run, such as history a Record starts with. It is
	// a record, not part of the request: ForModel drops it, so it never reaches
	// a provider.
	RunID RunID `json:"run_id,omitempty"`
	Role  Role  `json:"role"`
	// Parts holds the content of the Message. For a committed RoleToolResult,
	// Parts holds each text and image once in the Record, warm Sessions, and
	// Events.
	Parts []ContentPart `json:"parts,omitempty"`
	// ToolCalls are the calls of a reply, in the order the Model made them.
	// A Part the Model wrote after one of them says so
	// (ContentPart.AfterCalls).
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
	// ToolResult holds the result of a Tool call. Once committed as a
	// RoleToolResult Message, its Content is nil and the output lives in Parts.
	ToolResult *ToolResult `json:"tool_result,omitempty"`
	Usage      Usage       `json:"usage,omitzero"`
	StopReason StopReason  `json:"stop_reason,omitempty"`
	// Model is the model that wrote an assistant reply, as its provider
	// reported it, and is empty when the provider named none. It is a
	// record, not part of the request: ForModel drops it.
	Model string `json:"model,omitempty"`
	// Notice says what a notice is; it is set exactly on a Message with the
	// role RoleNotice.
	Notice *NoticeInfo `json:"notice,omitempty"`
}

// UserMessage returns a user Message of one text Part.
func UserMessage(text string) Message {
	return Message{Role: RoleUser, Parts: []ContentPart{{Kind: ContentKindText, Text: text}}}
}

// AssistantMessage returns an assistant Message of one text Part.
func AssistantMessage(text string) Message {
	return Message{Role: RoleAssistant, Parts: []ContentPart{{Kind: ContentKindText, Text: text}}}
}

// TextOf returns what a message says: its text and JSON Parts, in order, since
// JSON reaches a model as the text it is. Reasoning is not part of it;
// ReasoningOf returns that.
func TextOf(m Message) string { return partsText(m, ContentKindText, ContentKindJSON) }

// ReasoningOf returns a message's reasoning Parts' text, in order: the
// model's thinking, which a provider may require back (DeepSeek's
// reasoning_content) but which is never the answer.
func ReasoningOf(m Message) string { return partsText(m, ContentKindReasoning) }

func partsText(m Message, kinds ...ContentKind) string {
	var b strings.Builder
	for _, p := range m.Parts {
		if slices.Contains(kinds, p.Kind) {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

// PhaseOf says what part, a Part of m, is to the person. A Part keeps the
// phase its provider gave it. Text with none is told by the reply it is in:
// commentary when the reply goes on to call a Tool, and the answer when it
// calls none. It is empty for what has no phase: reasoning, the text of a reply
// cut off before either was known, and a Message that is no reply.
func (m Message) PhaseOf(part ContentPart) TextPhase {
	switch {
	case part.Phase != "":
		return part.Phase
	case m.Role != RoleAssistant, part.Kind != ContentKindText, m.StopReason == StopReasonCutOff:
		return ""
	case len(m.ToolCalls) > 0:
		return TextPhaseCommentary
	}
	return TextPhaseAnswer
}

// InOrder yields what a reply holds in the order its Model wrote it: each Tool
// call, after the Parts that stand before it, and at the end the Parts after the
// last call, with a nil call. The Parts and the calls are those of m.
func (m Message) InOrder() iter.Seq2[[]ContentPart, *ToolCall] {
	return func(yield func([]ContentPart, *ToolCall) bool) {
		rest := m.Parts
		for i := range m.ToolCalls {
			before := partsBefore(rest, i)
			if !yield(rest[:before:before], &m.ToolCalls[i]) {
				return
			}
			rest = rest[before:]
		}
		if len(rest) > 0 {
			yield(rest, nil)
		}
	}
}

// partsBefore is how many of parts stand before the call that has calls before
// it.
func partsBefore(parts []ContentPart, calls int) int {
	for i, p := range parts {
		if p.AfterCalls > calls {
			return i
		}
	}
	return len(parts)
}

// Clone returns a deep copy of m: changing the copy's Parts, ToolCalls,
// ToolResult or Notice, or their byte slices and maps, never changes m.
func (m Message) Clone() Message {
	out := m
	out.Parts = cloneParts(m.Parts)
	out.ToolCalls = cloneToolCalls(m.ToolCalls)
	if m.ToolResult != nil {
		tr := m.ToolResult.Clone()
		out.ToolResult = &tr
	}
	if m.Notice != nil {
		notice := *m.Notice
		out.Notice = &notice
	}
	return out
}

// ToolCall is a call the Model made to a Tool: the Tool's ID and the JSON
// Arguments, which the Session validates against the Tool's input schema.
type ToolCall struct {
	ID        ToolCallID `json:"id"`
	ToolID    string     `json:"tool_id"`
	Arguments []byte     `json:"arguments"`
	// Signature is an opaque provider artifact, for example the provider's
	// own ID for the item that carried the call. The adapter that streamed
	// the call sets it and reads it back on replay. Core carries it across
	// runtime operations but never interprets it, and ID stays the call ID.
	Signature []byte `json:"signature,omitempty"`
	// Envelope is set for a call the Model made through CallToolName: ToolID and
	// Arguments are those of the Tool that runs, and Written gives the call as
	// the Model wrote it.
	Envelope CallEnvelope `json:"envelope,omitzero"`
}

// ToolResultStatus says how a Tool call ended.
type ToolResultStatus string

// The statuses of a ToolResult. ToolResultStatusBlocked means an Extension
// refused the call, so the Tool did not run (Executed is false).
const (
	ToolResultStatusOK       ToolResultStatus = "ok"
	ToolResultStatusBlocked  ToolResultStatus = "blocked"
	ToolResultStatusFailed   ToolResultStatus = "failed"
	ToolResultStatusCanceled ToolResultStatus = "canceled"
)

// ToolResult is the outcome of a Tool call. A Tool sets Status, Content and
// Metadata. The Session sets CallID and Executed. A committed RoleToolResult
// Message holds the output in Message.Parts alone.
type ToolResult struct {
	CallID ToolCallID       `json:"call_id"`
	Status ToolResultStatus `json:"status"`
	// Content holds the output a Tool returns and that PreToolDecision and
	// PostToolUse can inspect or replace. It is nil in a committed Message.
	Content  []ContentPart     `json:"content,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
	// SafeError is the failure text the Model and subscribers read. The Session
	// fills it from an error a Tool returns only with what the error makes
	// public (see PublicError); a Tool may also set it itself.
	SafeError string `json:"safe_error,omitempty"`
	// Code says why a call failed without running or while running, so a
	// subscriber need not read SafeError: tool_resolution_failure,
	// tool_argument_failure, tool_execution_failure, deadline_exceeded, or
	// interrupted when the writer of the Session stopped before the call was
	// answered. Core owns it: it is set where a failed call is settled and
	// cleared on any result a Tool, a PostToolUse or a PreToolDecision produces.
	// A blocked call has none (its Status says so).
	Code ErrorCode `json:"code,omitempty"`
	// Executed reports whether the Tool's executor was started. Core owns it:
	// a call that was blocked, rejected, or never started because the Run
	// ended has Executed false. A Tool canceled while it ran keeps it true,
	// because it may have done its work.
	Executed bool `json:"executed"`
	// Spilled is set by Core, never by a Tool or an extension, when the text
	// of the result was longer than one page. The committed Message's Parts
	// hold a preview and a ref, and the full text is the Entry at Spilled.Seq of
	// the Record (see SpilledResult).
	Spilled *SpilledResult `json:"spilled,omitempty"`
}

// Clone returns a deep copy of r: its Content, Metadata and Spilled are not
// shared with r.
func (r ToolResult) Clone() ToolResult {
	out := r
	out.Content = cloneParts(r.Content)
	out.Metadata = maps.Clone(r.Metadata)
	if r.Spilled != nil {
		out.Spilled = new(*r.Spilled)
	}
	return out
}

// Usage counts tokens for one model call or an aggregate of calls.
// InputTokens covers every prompt token the provider processed, cached or
// not; CacheReadTokens and CacheWriteTokens are the parts of InputTokens served
// from and written to the provider's prompt cache.
type Usage struct {
	InputTokens      uint64 `json:"input_tokens,omitempty"`
	OutputTokens     uint64 `json:"output_tokens,omitempty"`
	TotalTokens      uint64 `json:"total_tokens,omitempty"`
	CacheReadTokens  uint64 `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens uint64 `json:"cache_write_tokens,omitempty"`
}

// Add returns the tokens of u and other together.
func (u Usage) Add(other Usage) Usage {
	return Usage{
		InputTokens:      u.InputTokens + other.InputTokens,
		OutputTokens:     u.OutputTokens + other.OutputTokens,
		TotalTokens:      u.TotalTokens + other.TotalTokens,
		CacheReadTokens:  u.CacheReadTokens + other.CacheReadTokens,
		CacheWriteTokens: u.CacheWriteTokens + other.CacheWriteTokens,
	}
}

// StopReason is why a model call or a Turn stopped. A Message's StopReason is
// the Model's: StopReasonToolCalls when it called Tools, and
// StopReasonMaxTokens when the output limit cut it off, even next to Tool
// calls.
type StopReason string

// The stop reasons. The empty StopReason means no model call ended the Message.
const (
	StopReasonEndTurn   StopReason = "end_turn"
	StopReasonToolCalls StopReason = "tool_calls"
	StopReasonMaxTokens StopReason = "max_tokens"
	// StopReasonError is the word of a Model whose reply broke off for a reason
	// that is no other's. Such a reply is no answer: a ReplyBuilder refuses it as
	// a model_failure. A Model that knows why returns an error instead.
	StopReasonError StopReason = "error"
	// StopReasonCutOff marks a reply whose stream broke before the Model finished:
	// the Message keeps the text received so far. It stays in the Transcript,
	// and a Model is sent it only when a notice after it says why it was cut;
	// one whose stream was sent again has no such notice (see core.ForModel).
	StopReasonCutOff StopReason = "cut_off"
)

// NoticeSource says who wrote a notice.
type NoticeSource string

const (
	// NoticeSourceGotato is a notice the runtime wrote itself, such as a
	// continuation or the time away.
	NoticeSourceGotato NoticeSource = "gotato"
	// NoticeSourceService is a notice a service or an extension wrote.
	NoticeSourceService NoticeSource = "service"
)

// NoticeInfo is what a Message of the role RoleNotice says about itself.
type NoticeInfo struct {
	// Kind is a short label: one of Gotato's own kinds, or the service's.
	Kind   string       `json:"kind"`
	Source NoticeSource `json:"source"`
	// CausedBy is the number of the Event that caused a notice of Gotato's
	// own, when one did.
	CausedBy uint64 `json:"caused_by,omitempty"`
}

// SpilledResult marks a Tool Result whose full text is a tool_result_spilled
// Entry of the Record: Seq is the Entry's position, Bytes the size of the text.
// Its RecordRef names the Record that holds the Entry when it is not the Record of
// the Message: a fork inherits the Messages of its parent and keeps their
// bodies in the parent's log, as an inherited Segment does (SegmentSource). It
// is empty for a Message the Record wrote itself. A read refuses the body when
// the Record under it has another epoch.
type SpilledResult struct {
	RecordRef

	Seq   uint64 `json:"seq"`
	Bytes int    `json:"bytes"`
	// NoteBytes is how much of the end of the Message's text tells the model how
	// to read the rest. What stands before it is the start of the full text.
	NoteBytes int `json:"note_bytes"`
}

// RecordRef names the Record that holds some Entries, and the epoch the
// reference was made in. It is the "which Record" of a SegmentSource and of a
// SpilledResult, and it is flat in JSON.
type RecordRef struct {
	// SessionID names the Session whose Record holds the Entries, or is
	// empty when it is the Record the reference is in. What a fork inherits
	// names its parent here.
	SessionID SessionID `json:"session_id,omitempty"`
	// RecordEpoch is the epoch of that Record when SessionID is set. A read
	// treats the Entries as removed when the Record under SessionID has another
	// epoch, since it was deleted and created again, so a fork never reads
	// another Session's Entry as its own history.
	// [DATA-LOSS] a Session ID can be reused after Delete, so without the epoch a fork would read another Session's Entries as its parent's history.
	RecordEpoch string `json:"record_epoch,omitempty"`
}
