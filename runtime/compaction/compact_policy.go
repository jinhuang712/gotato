package compaction

import "time"

// defaultCeiling is the ceiling a model's window gives: the window less the
// larger of a tenth of it and defaultReserveTokens, 180K for a 200K window. It
// is 0, no ceiling, when the window is unknown or too small to leave any.
func defaultCeiling(window int) int {
	if window <= 0 {
		return 0
	}
	return max(window-max(window/reserveWindowDivisor, defaultReserveTokens), 0)
}

// CompactPolicy keeps the numbers a compaction works to: when it is due and
// how much the Segments may hold. The parts that decide and build are the
// Compactor's own (Trigger, Cutter, Builder, RecapWriter, Picker), each with
// the settings it needs.
//
// Past the ceiling, estimated in tokens, the Session is compacted before the
// model call that would send more; a request the provider refuses as too long
// is compacted once and sent again (AutoCompactor).
//
// Past the soft ceiling, a Runner compacts a Session as soon as its Run ends,
// and the default Trigger before the next Run's first model call when that
// did not happen; never in the middle of a Run, so no work is cut short. The
// ceiling guards a size that fails; the soft ceiling is a size that costs more.
// SoftCeilingTokens above 0 is the soft ceiling in force. At 0 there is none,
// and a Runner fills it: from the Model's price tier
// (ModelFacts.PriceTierTokens), else with 400K tokens when the ceiling is
// higher. A negative one turns it off.
//
// CeilingTokens above 0 is the ceiling in force. At 0 it is
// defaultCeiling(WindowTokens), so a model whose window is known is compacted
// past it by default, and with no window there is no ceiling. A negative
// CeilingTokens turns the ceiling off. WindowTokens is the Model's context
// window, 0 when unknown. DropReasoning leaves the reasoning out of the
// Messages every compaction keeps (ModelFacts.RoundReasoning). A Compactor
// embeds a CompactPolicy, so Compact on demand and the automatic compaction
// share one set of numbers.
//
// The zero CompactPolicy is valid and does little: with no window and no
// ceiling the ceiling trigger is off, so it compacts only a request the
// provider refused as too long. Set WindowTokens, from
// Model.Config().Facts.Window.Tokens(), or CeilingTokens to compact before the
// limit. A Runner fills the window from the Agent's Model.
type CompactPolicy struct {
	CeilingTokens     int
	WindowTokens      int
	SoftCeilingTokens int
	DropReasoning     bool
	// SegmentBudgetTokens is the most the Segments together may hold, in
	// provider tokens, before the oldest are merged. A Segment gets half of
	// it at the measured rate (SegmentInfo.BudgetTokens). 0 means an eighth of the room
	// the lower of the ceiling and the soft ceiling in force leaves
	// (segmentsBudget), or defaultSegmentsBudgetTokens with neither. Under
	// this automatic limit ModelRecap can suggest a smaller budget for the
	// current close and its merge. A positive setting fixes the budget.
	SegmentBudgetTokens int
	// Location is the time zone of the times a Segment, a merge's digest or
	// Recap, a Recap ask and read_segment show. Nil means UTC.
	Location *time.Location
}

// limits are the numbers of a CompactPolicy in force, in the provider's tokens.
type limits struct {
	// ceiling, soft and window are 0 when there is none.
	ceiling, soft, window int
	// budget is the most the Segments together may hold, and fixed says that a
	// Recap may not suggest a smaller one.
	budget int
	fixed  bool
}

// inForce resolves what 0 and a negative number stand for in p.
func (p CompactPolicy) inForce() limits {
	l := limits{ceiling: p.EffectiveCeilingTokens(), soft: max(p.SoftCeilingTokens, 0), window: max(p.WindowTokens, 0)}
	if p.SegmentBudgetTokens > 0 {
		l.budget, l.fixed = p.SegmentBudgetTokens, true
		return l
	}
	line := l.ceiling
	if l.soft > 0 && (line == 0 || l.soft < line) {
		// Segments that alone pass the soft ceiling would compact every Run
		// and never bring the Context under it.
		line = l.soft
	}
	l.budget = segmentsBudget(line)
	return l
}

// advice is the largest Segments' budget a Recap may suggest. Zero leaves it no
// choice, as with a fixed budget or one that is at the minimum already.
func (l limits) advice() int {
	if l.fixed || l.budget <= leastSegmentsBudgetTokens {
		return 0
	}
	return l.budget
}

// EffectiveCeilingTokens is the ceiling in force: CeilingTokens when set, else the one the
// window gives, else 0 for none.
func (p CompactPolicy) EffectiveCeilingTokens() int {
	switch {
	case p.CeilingTokens > 0:
		return p.CeilingTokens
	case p.CeilingTokens < 0:
		return 0
	}
	return defaultCeiling(p.WindowTokens)
}

// overriddenBy returns p with every number that o sets in its place: a
// CeilingTokens or SoftCeilingTokens that is not 0 (a negative one turns that
// ceiling off), a positive WindowTokens or SegmentBudgetTokens, a Location,
// and DropReasoning when o has it.
func (p CompactPolicy) overriddenBy(o CompactPolicy) CompactPolicy {
	if o.CeilingTokens != 0 {
		p.CeilingTokens = o.CeilingTokens
	}
	if o.WindowTokens > 0 {
		p.WindowTokens = o.WindowTokens
	}
	if o.SoftCeilingTokens != 0 {
		p.SoftCeilingTokens = o.SoftCeilingTokens
	}
	if o.SegmentBudgetTokens > 0 {
		p.SegmentBudgetTokens = o.SegmentBudgetTokens
	}
	if o.Location != nil {
		p.Location = o.Location
	}
	p.DropReasoning = p.DropReasoning || o.DropReasoning
	return p
}

func (p CompactPolicy) location() *time.Location {
	if p.Location == nil {
		return time.UTC
	}
	return p.Location
}

// segmentsBudget returns the most the Segments of a Context may hold, in
// tokens, under the ceiling in force: an eighth of the room the ceiling leaves
// once the kept tail and what the model reads again are in, so that however
// often a Session compacts, seven eighths of that room are left for its work.
// It is defaultSegmentsBudgetTokens when there is no ceiling (ceiling 0). When
// the Segments pass it, the oldest are merged (a merge).
func segmentsBudget(ceiling int) int {
	if ceiling <= 0 {
		return defaultSegmentsBudgetTokens
	}
	room := ceiling - min(defaultTailTokens, ceiling/tailWindowDivisor) - min(rereadTokens, ceiling/rereadDivisor)
	least := max(min(leastSegmentsBudgetTokens, ceiling/smallCeilingDivisor), 1)
	return min(max(room/segmentsRoomDivisor, least), mostSegmentsBudgetTokens)
}

// The numbers behind the ceiling and the Segments' budget, in tokens.
const (
	// defaultReserveTokens is the least room the default ceiling leaves in the
	// window, for a reply and a Recap, and reserveWindowDivisor makes it a
	// tenth of the window when that is more.
	defaultReserveTokens = 16000
	reserveWindowDivisor = 10
	// segmentsRoomDivisor is the share of the room that was least wrong in the
	// worst of 72 cases, in cost and in requests, worked out from how often
	// 227 recorded conversations drew on what was said before, by how far back
	// it was: 12%.
	segmentsRoomDivisor = 8
	// rereadTokens is what a compaction makes the model read again, beyond what
	// it reads again at any time: 32K tokens in 305 recorded compactions, all
	// within 40 requests. A small ceiling leaves less to read again, a third at
	// most.
	rereadTokens        = 32000
	rereadDivisor       = 3
	smallCeilingDivisor = 4
	// mostSegmentsBudgetTokens is the most the default budget allows: every
	// request of a Session pays for its Segments, however large the window.
	mostSegmentsBudgetTokens = 50000
	// defaultSegmentsBudgetTokens is the budget with neither a ceiling nor a
	// soft one, so with no part of it to take.
	defaultSegmentsBudgetTokens = 32000
)
