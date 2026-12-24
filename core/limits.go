package core

import (
	"cmp"
	"time"
)

// Limits bounds what a Session accepts and how long it waits. A zero
// field means its default (see DefaultLimits). The Message and Transcript limits
// are in bytes and counts of the committed Transcript; the deadlines apply to
// one model call and one Tool call.
type Limits struct {
	MaxMessages uint32
	// MaxMessageBytes bounds one Message. A Model's reply is held to it while
	// it streams: the call is stopped, with limit_exceeded, before the reply
	// grows past it.
	MaxMessageBytes uint64
	// MaxTranscriptBytes bounds the Transcript the model is sent, as it is
	// encoded. An automatic compaction (package compaction) is due at half of
	// it.
	MaxTranscriptBytes  uint64
	MaxSteerMessages    uint32
	MaxFollowUpMessages uint32
	// MaxNotices bounds the notices that wait for the next model call
	// (Session.Notice). Of Gotato's own notices, time_away waits like one of a
	// service; the others are committed at once and not bounded by it.
	MaxNotices uint32
	// MaxTruncatedContinuations bounds, per Run, how many Turns that stopped
	// at the Model's output limit without a Tool Call are continued with
	// the continue notice instead of settling the Run on a cut-off
	// Message. Zero (the default) settles as before.
	MaxTruncatedContinuations uint32
	// MaxParallelTools bounds the workers one Turn may run at once. One (the
	// default) keeps a batch sequential.
	MaxParallelTools uint32
	// ModelCallDeadline and ToolCallDeadline end one Model call or one Tool
	// call that hangs. A Tool call past its deadline fails with
	// deadline_exceeded and the Run goes on, after a short grace for what the
	// Tool returns when its ctx ends, even when the Tool ignores its ctx. Zero
	// is the default, 2 minutes; a negative value means no deadline, so only
	// the Run's ctx ends the call.
	ModelCallDeadline time.Duration
	ToolCallDeadline  time.Duration
	// SpillPreviewBytes is the start of a spilled Tool Result that stays in the
	// Context, in bytes, cut on a rune boundary. Zero means 8000, about 2K
	// tokens. It never passes the ReadBack's page size, so the preview is
	// always the start of page 1. The core writes the line after it that
	// names the ref (WithReadBack).
	SpillPreviewBytes uint32
}

// DefaultLimits returns the limits a Session applies. A zero field of
// Limits always means its default, with or without WithLimits, so
// WithLimits(Limits{MaxParallelTools: 4}) changes that one field and
// keeps the rest. DefaultLimits is for reading the defaults.
//
// The core counts no Turns or Tool calls and sets no deadline on a Run: a Run
// ends by the Model's final reply, by its ctx, by a TurnStopper or by the
// compaction ceiling. A team that wants a Turn or call cap writes a
// TurnStopper; a Run's deadline is the ctx the caller passes.
//
// The closing results a failed Run commits for the Tool calls it left without
// a result are exempt from MaxMessages, MaxMessageBytes and
// MaxTranscriptBytes: the Run may be ending on one of those limits, and a Tool
// call without a result would make every later request invalid.
func DefaultLimits() Limits {
	return Limits{
		MaxMessages:         defaultMaxMessages,
		MaxMessageBytes:     defaultMaxMessageBytes,
		MaxTranscriptBytes:  defaultMaxTranscriptBytes,
		MaxSteerMessages:    defaultMaxSteerMessages,
		MaxFollowUpMessages: defaultMaxFollowUpMessages,
		MaxNotices:          defaultMaxNotices,
		MaxParallelTools:    defaultMaxParallelTools,
		ModelCallDeadline:   defaultCallDeadline,
		ToolCallDeadline:    defaultCallDeadline,
		SpillPreviewBytes:   defaultSpillPreviewBytes,
	}
}

// The defaults of Limits, which DefaultLimits reports.
const (
	defaultMaxMessages         = 10000
	defaultMaxMessageBytes     = 4 << 20
	defaultMaxTranscriptBytes  = 32 << 20
	defaultMaxSteerMessages    = 8
	defaultMaxFollowUpMessages = 4
	defaultMaxNotices          = 16
	defaultMaxParallelTools    = 1
	// defaultCallDeadline is the default of both ModelCallDeadline and
	// ToolCallDeadline.
	defaultCallDeadline = 2 * time.Minute
	// defaultSpillPreviewBytes is about 2K tokens (bytes divided by 4).
	defaultSpillPreviewBytes = 8000
)

// maxEndedCallGrace is the longest a Run waits, once the ctx of a Tool call
// ended, for what the Tool returns: long enough to hand back what it has, and
// short enough that a person who stopped the Run does not wait for it.
const maxEndedCallGrace = 500 * time.Millisecond

// endedCallGrace is maxEndedCallGrace, or ToolCallDeadline when that is set
// and shorter, so the grace never outlasts the time the call itself had.
func (l Limits) endedCallGrace() time.Duration {
	if l.ToolCallDeadline > 0 {
		return min(maxEndedCallGrace, l.ToolCallDeadline)
	}
	return maxEndedCallGrace
}

// withDefaults returns l with every zero field set to its default.
// MaxTruncatedContinuations is the one field whose default is zero.
func (l Limits) withDefaults() Limits {
	d := DefaultLimits()
	l.MaxMessages = cmp.Or(l.MaxMessages, d.MaxMessages)
	l.MaxMessageBytes = cmp.Or(l.MaxMessageBytes, d.MaxMessageBytes)
	l.MaxTranscriptBytes = cmp.Or(l.MaxTranscriptBytes, d.MaxTranscriptBytes)
	l.MaxSteerMessages = cmp.Or(l.MaxSteerMessages, d.MaxSteerMessages)
	l.MaxFollowUpMessages = cmp.Or(l.MaxFollowUpMessages, d.MaxFollowUpMessages)
	l.MaxNotices = cmp.Or(l.MaxNotices, d.MaxNotices)
	l.MaxParallelTools = cmp.Or(l.MaxParallelTools, d.MaxParallelTools)
	l.ModelCallDeadline = cmp.Or(l.ModelCallDeadline, d.ModelCallDeadline)
	l.ToolCallDeadline = cmp.Or(l.ToolCallDeadline, d.ToolCallDeadline)
	l.SpillPreviewBytes = cmp.Or(l.SpillPreviewBytes, d.SpillPreviewBytes)
	return l
}
