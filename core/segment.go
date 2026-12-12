package core

import (
	"slices"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// Segment is one stretch of a Session's history that a compaction closed (see
// GLOSSARY.md). It is written once, as its own Event (SegmentClosed), and
// never again: the Messages that render it are frozen at that moment, because
// a provider's prompt cache reads the bytes of the prefix. Rendering a
// Segment is the work of the code that closes it; the Record only keeps what
// that code hands it.
type Segment struct {
	// Number names the Segment in its Session. Numbers grow by one with
	// every Segment closed, and a Segment a fork inherits keeps its number.
	Number int `json:"number"`
	// From and To are the times the stretch began and ended.
	From time.Time `json:"from,omitzero"`
	To   time.Time `json:"to,omitzero"`
	// Source says which Entries of which Record the Segment covers, so the
	// original Messages can be read back by number range.
	Source SegmentSource `json:"source"`
	// Messages are the Messages that render the Segment in the Context,
	// word for word what the model is sent. They are never rewritten.
	Messages []models.Message `json:"messages,omitempty"`
	// Rendered is how many Messages render the Segment: len(Messages).
	Rendered int `json:"rendered"`
	// ToolCalls are the lines that stand for the Tool calls the Segment
	// closed over, in order, whether the Context shows them or not.
	ToolCalls []ToolCallLine `json:"tool_calls,omitempty"`
	// Recap is the text the Segment ends with, or empty when the Recap
	// failed or none was asked for.
	Recap string `json:"recap,omitempty"`
	// LoadedTools are the loaded Tools (qualified IDs) the Segment's stretch called.
	LoadedTools []string `json:"loaded_tools,omitempty"`
	// Merged lists the Segments this one stands for, oldest first, when it
	// is the merged Segment that opens the Context (see MergedSegment). It
	// is empty for a Segment a compaction closed. The Messages that render
	// a merged Segment hold the user's words and its Recap; the originals stay
	// readable by number, from what Merged records of each.
	Merged []MergedSegment `json:"merged,omitempty"`
}

// MergedSegment is what a merged Segment keeps of one Segment it replaced:
// enough to find its Messages in the log again, so a Segment that is no
// longer in the Context stays readable by its own number.
type MergedSegment struct {
	Number int           `json:"number"`
	From   time.Time     `json:"from,omitzero"`
	To     time.Time     `json:"to,omitzero"`
	Source SegmentSource `json:"source"`
}

// Numbers returns the numbers the Segment stands for: the Segments it merged,
// or its own number when it merged none.
func (s Segment) Numbers() []int {
	if len(s.Merged) == 0 {
		return []int{s.Number}
	}
	out := make([]int, len(s.Merged))
	for i, merged := range s.Merged {
		out[i] = merged.Number
	}
	return out
}

// SegmentSource says which part of which Record a Segment covers. The Record is
// the RecordRef: a Segment a fork inherits names its parent.
type SegmentSource struct {
	models.RecordRef
	// FromNumber and ToNumber are the numbers of the first and the last
	// Entry of the stretch, both included.
	FromNumber uint64 `json:"from_number,omitempty"`
	ToNumber   uint64 `json:"to_number,omitempty"`
}

// ToolCallRecapArgument is the argument of a Tool call in which the model may
// write a tool call recap: a short phrase with no punctuation that says what
// the call is for. Every Tool takes it, declared in its schema or not: the
// Loop takes it out of the arguments before it checks them and runs the Tool,
// and the call in the history keeps it, so a Segment keeps it on the call's
// line (ToolCallLine.ToolCallRecap) once the call itself is compacted. A Tool
// declares it to ask the model for one.
const ToolCallRecapArgument = "tool_call_recap"

// ToolCallLine is one Tool call of a Segment, as the one line that stands for
// it. A call repeated with the same arguments is one line with Count above 1.
type ToolCallLine struct {
	At     time.Time `json:"at,omitzero"`
	ToolID string    `json:"tool_id"`
	// ToolCallRecap is the tool call recap the model wrote in the call
	// (ToolCallRecapArgument), on one line; Args then leaves it out.
	ToolCallRecap string                  `json:"tool_call_recap,omitempty"`
	Args          string                  `json:"args,omitempty"`
	Status        models.ToolResultStatus `json:"status,omitempty"`
	// Code is the error code of a call that failed.
	Code  string `json:"code,omitempty"`
	Count int    `json:"count,omitempty"`
}

// MessagePosition says where in the Record a Message was committed, and when.
type MessagePosition struct {
	ID     models.MessageID `json:"id"`
	Number uint64           `json:"number,omitempty"`
	Time   time.Time        `json:"time,omitzero"`
}

// Clone returns a copy of the Segment that shares nothing with it.
func (s Segment) Clone() Segment {
	out := s
	out.Messages = make([]models.Message, len(s.Messages))
	for i, message := range s.Messages {
		out.Messages[i] = message.Clone()
	}
	out.ToolCalls = slices.Clone(s.ToolCalls)
	out.LoadedTools = slices.Clone(s.LoadedTools)
	out.Merged = slices.Clone(s.Merged)
	return out
}
