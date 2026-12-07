package core

import (
	"context"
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
	MaxMessageBytes     uint64
	MaxTranscriptBytes  uint64
	MaxSteerMessages    uint32
	MaxFollowUpMessages uint32
	// MaxNotices bounds the notices that wait for the next model call
	// (Session.Notice). Gotato's own notices are not
	// queued and not bounded by it.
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

// TruncatedContinuationText is the text of the continue notice a Run goes on
// with after a Turn stopped at the output limit without a Tool Call (see
// Limits.MaxTruncatedContinuations), when the reply held no text: the Model
// ran out of room while it reasoned.
const TruncatedContinuationText = "Your last reply hit the output limit before any text. Keep your reasoning short this time, then call a tool or write your answer, going on from any part already written above."

// TruncatedContinuationMidText is the text of the continue notice when the
// reply stopped in the middle of its text. A Model told only that it was cut
// off begins its answer again; told where the text stops, it goes on from
// there.
const TruncatedContinuationMidText = "Your last reply hit the output limit mid-text. Go on exactly where the text stops, and repeat nothing."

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
func DefaultLimits() Limits { return defaultLimits() }

func defaultLimits() Limits {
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
)

// defaultSpillPreviewBytes is Limits.SpillPreviewBytes by default: the
// start of a spilled result that stays in the Context, about 2K tokens (bytes
// divided by 4).
const defaultSpillPreviewBytes = 8000

// A Tool's progress reports are bounded per call: past either cap they are
// dropped, and the call goes on.
const (
	maxToolProgressBytes   = 1 << 20
	maxToolProgressUpdates = 1000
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
	d := defaultLimits()
	l.MaxMessages = orDefault(l.MaxMessages, d.MaxMessages)
	l.MaxMessageBytes = orDefault(l.MaxMessageBytes, d.MaxMessageBytes)
	l.MaxTranscriptBytes = orDefault(l.MaxTranscriptBytes, d.MaxTranscriptBytes)
	l.MaxSteerMessages = orDefault(l.MaxSteerMessages, d.MaxSteerMessages)
	l.MaxFollowUpMessages = orDefault(l.MaxFollowUpMessages, d.MaxFollowUpMessages)
	l.MaxNotices = orDefault(l.MaxNotices, d.MaxNotices)
	l.MaxParallelTools = orDefault(l.MaxParallelTools, d.MaxParallelTools)
	l.ModelCallDeadline = orDefault(l.ModelCallDeadline, d.ModelCallDeadline)
	l.ToolCallDeadline = orDefault(l.ToolCallDeadline, d.ToolCallDeadline)
	l.SpillPreviewBytes = orDefault(l.SpillPreviewBytes, d.SpillPreviewBytes)
	return l
}

func orDefault[T comparable](v, def T) T {
	var zero T
	if v == zero {
		return def
	}
	return v
}

// millis returns d in milliseconds, with its sub-millisecond part, as every
// ...MS field of an Event or a result carries it.
func millis(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// boundedContext derives a context from parent that ends after duration, or
// only when canceled when duration is not positive.
func boundedContext(parent context.Context, duration time.Duration) (context.Context, context.CancelFunc) {
	if duration > 0 {
		return context.WithTimeout(parent, duration)
	}
	return context.WithCancel(parent)
}

// controlCapacity turns a configured control-message limit into the limit of a
// control queue.
func controlCapacity(limit uint32) int {
	if limit > maxControlCapacity {
		return maxControlCapacity
	}
	return int(limit)
}

// maxControlCapacity bounds the control queues, whatever the
// configured limit.
const maxControlCapacity = 1024

// limitExceededUint32 reports whether value is over limit.
func limitExceededUint32(limit, value uint32) bool {
	return value > limit
}

// limitExceededUint64 reports whether value is over limit.
func limitExceededUint64(limit, value uint64) bool {
	return value > limit
}
