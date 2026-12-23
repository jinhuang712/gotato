package compaction

import (
	"context"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// CeilingTrigger is the default Trigger: a compaction is due when the provider
// refused the request as too long (why: overflow), when the Context is past the
// ceiling in force (past_ceiling), and, on a Run's first Turn, when the Context
// is past the soft ceiling (past_soft_ceiling) and when the Segments together
// are past their budget (past_budget, which merges the oldest and closes
// nothing). It is checked in that order.
type CeilingTrigger struct{}

// Due implements Trigger.
func (CeilingTrigger) Due(_ context.Context, state TurnState) (core.CompactionWhy, bool) {
	switch {
	case state.Overflow:
		return core.CompactionWhyOverflow, true
	case state.CeilingTokens > 0 && state.Tokens > state.CeilingTokens:
		return core.CompactionWhyPastCeiling, true
	case state.Turn == 1 && state.SoftCeilingTokens > 0 && state.Tokens > state.SoftCeilingTokens:
		return core.CompactionWhyPastSoftCeiling, true
	case state.Turn == 1 && state.SegmentTokens > state.BudgetTokens:
		// A merge that failed before is tried again here.
		return core.CompactionWhyPastBudget, true
	}
	return "", false
}

// TailBudget is the default Cutter. With KeepMessages above 0 the tail is the
// last KeepMessages Messages. Without, it is the latest Run's Turns within
// TailTokens (20K tokens by default), and no more than a quarter of the window,
// or of the ceiling when no window is known, counted at the provider's rate.
type TailBudget struct {
	// KeepMessages is the number of most recent Messages to keep in the tail.
	KeepMessages int
	// TailTokens is the most the kept tail holds when KeepMessages is 0, before
	// the quarter of the window (or of the ceiling) caps it.
	TailTokens int
}

// defaultTailTokens is the most the kept tail holds when a compaction names no
// KeepMessages and no TailTokens.
const defaultTailTokens = 20000

// tailWindowDivisor makes the kept tail at most a quarter of the model's
// window (or of the ceiling when the window is unknown), so a few long Turns
// cannot fill the room a compaction frees.
const tailWindowDivisor = 4

// Cut implements Cutter.
func (t TailBudget) Cut(stretch []models.Message, info CutInfo) int {
	if t.KeepMessages > 0 {
		return turnCut(stretch, len(stretch)-t.KeepMessages)
	}
	budget := orDefault(t.TailTokens, defaultTailTokens)
	base := info.WindowTokens
	if base <= 0 {
		base = info.CeilingTokens
	}
	if base > 0 {
		budget = min(budget, base/tailWindowDivisor)
	}
	return turnCut(stretch, withinBudget(stretch, rate(info.TokenRate).estimated(budget), runStart(stretch, info.CurrentRun)))
}

// OldestToHalf is the default Picker: it takes the oldest Segments until the
// ones left fit in half the budget, and at least two, so a merge always
// shortens the Context.
type OldestToHalf struct{}

// minMergeSegments is the fewest Segments a merge replaces.
const minMergeSegments = 2

// Pick implements Picker.
func (OldestToHalf) Pick(segments []core.Segment, budgetTokens int) int {
	if len(segments) < minMergeSegments {
		return 0
	}
	sizes := make([]int, len(segments))
	total := 0
	for i, segment := range segments {
		sizes[i] = estimateTokens(segment.Messages)
		total += sizes[i]
	}
	if total <= budgetTokens {
		return 0
	}
	count, left := len(segments), 0
	for count > minMergeSegments && left+sizes[count-1] <= budgetTokens/2 {
		count--
		left += sizes[count]
	}
	return count
}

// CeilingTrigger, OldestToHalf and TailBudget each implement an Extension,
// which the compiler checks here.
var _ Trigger = CeilingTrigger{}
var _ Picker = OldestToHalf{}
var _ Cutter = TailBudget{}
