package compaction

import (
	"cmp"
	"context"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// CompactConfig is what one Compact call changes about the Compactor it runs.
// The numbers it sets (CompactPolicy) replace the Compactor's for this call
// when they are not zero, so an on-demand merge can name a Segment budget of
// its own.
type CompactConfig struct {
	CompactPolicy

	// KeepMessages is the number of most recent Messages to keep in the tail,
	// for this call: it replaces the Compactor's Cutter with
	// TailBudget{KeepMessages: n}. The cut moves forward to a Turn boundary so
	// a tool call keeps its result, and further only for the bytes, as the
	// Cutter's does. 0 leaves the Cutter as it is.
	KeepMessages int
	// MinTokens skips the compaction when the stretch since the last
	// Checkpoint is estimated below it. 0 always compacts.
	MinTokens int
	// Recap replaces the Compactor's RecapWriter for this call; nil leaves it.
	Recap RecapWriter
}

// CompactOption sets something about a Compact call that the CompactConfig
// does not hold: what only the caller that knows the Session's life can say.
type CompactOption func(*compacting)

// WithRecapContext gives Compact the func that builds the request the next
// model call would send if the Session held the given Messages. Compact asks it
// for the Context up to the last Message it closes, which a Recap written by a
// model (ModelRecap) sends as its prefix, so the provider's cache is read.
// host.Runner sets it. Without it, a ModelRecap fails and the Segment has no
// Recap (Compaction.RecapError says so).
func WithRecapContext(build func(context.Context, []models.Message) (models.ModelRequest, error)) CompactOption {
	return func(c *compacting) { c.context = build }
}

// WithCompactionWhy says why the compaction runs, for its Events: on demand
// (the default), past the ceiling, on an overflow, or before the Session
// leaves memory.
func WithCompactionWhy(why core.CompactionWhy) CompactOption {
	return func(c *compacting) { c.why = why }
}

// CompactReason says why a compaction closed nothing, in Result.Reason.
type CompactReason string

const (
	// CompactReasonBelowMinTokens means the stretch since the last Checkpoint is
	// below CompactConfig.MinTokens.
	CompactReasonBelowMinTokens CompactReason = "below_min_tokens"
	// CompactReasonNothingToClose means the kept tail covers the whole stretch.
	CompactReasonNothingToClose CompactReason = "nothing_to_close"
)

// Result reports a Compact call. Compaction is present only when a Segment
// was closed (Replaced is true); Reason says why not otherwise. TokensBefore
// and TokensAfter size the Context in the provider's tokens, as far as its
// counts tell them.
type Result struct {
	SessionID      string           `json:"session_id"`
	Replaced       bool             `json:"replaced"`
	Reason         CompactReason    `json:"reason,omitempty"`
	MessagesBefore int              `json:"messages_before"`
	MessagesAfter  int              `json:"messages_after"`
	TokensBefore   int              `json:"tokens_before"`
	TokensAfter    int              `json:"tokens_after"`
	Compaction     *core.Compaction `json:"compaction,omitempty"`
	// Merge reports the merge of the oldest Segments that followed the Segment's
	// closing, when the Segments passed their budget: merged, or why not
	// (MergeReasonRecapFailed, MergeReasonWriteFailed). It is absent when the
	// Segments fit their budget.
	Merge *MergeResult `json:"merge,omitempty"`
}

// Compact closes everything since the last Checkpoint, less a kept tail, into
// a Segment built by the Compactor's Builder (by default the user's Messages and
// each Run's final reply word for word, an over-long one folded, and then one
// ref for the tool calls between two of them and the Recap the Compactor's
// writer writes, or a line per tool call with no Recap). It appends the Segment (a
// segment_closed Entry) and the Checkpoint that lists it (the compaction_ended
// Event) in one step, between a compaction_started and, when the write fails,
// a compaction_failed. The Messages it closes stay in the store, and a load
// starts after them. It must not run while a Run is using the Session
// (AutoCompact runs it at the sanctioned point).
//
// The kept tail starts at a Turn boundary, so a tool call is never separated
// from its result (see Compactor).
//
// A Recap that fails leaves the Segment without one (Compaction.Recap is
// "none" and Compaction.RecapError says why; the usage of a model call that
// was made is still recorded). A stretch below cfg.MinTokens, or one the tail
// covers whole, is left as it is and returns a Result with Replaced false and
// a Reason. A Compactor that cannot work as set (Compactor.Validate) is an
// error before anything is compacted. A part that fails or breaks the frame's
// rules (ErrBadPart) drops the compaction, with an error.
func Compact(ctx context.Context, store SegmentStore, c Compactor, cfg CompactConfig, opts ...CompactOption) (Result, error) {
	c.CompactPolicy = c.overriddenBy(cfg.CompactPolicy)
	if cfg.Recap != nil {
		c.Recap = cfg.Recap
	}
	if cfg.KeepMessages > 0 {
		c.Cut = TailBudget{KeepMessages: cfg.KeepMessages}
	}
	call := compacting{Compactor: c, store: store, limits: c.inForce(), minTokens: cfg.MinTokens}
	for _, opt := range opts {
		opt(&call)
	}
	call.why = cmp.Or(call.why, core.CompactionWhyOnDemand)
	return call.run(ctx)
}
