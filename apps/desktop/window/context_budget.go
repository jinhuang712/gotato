package window

import (
	"context"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// segmentBudgetBar is the width of the bar that fills as the segments near
// their budget.
const segmentBudgetBar = 54

// segmentBudget is the most the active segments may hold together before the
// oldest are merged, as an inspection gave it: in estimated tokens. Zero is not
// known.
type segmentBudget struct {
	at     budgetMoment
	tokens int
}

// budgetMoment is what the budget was read for: how many compactions there were
// and, while no Run goes, the last Event. The budget is read again when a compaction
// changed the segments and when a Run settled, which can have been on another
// model, and never for an Event of a Run.
type budgetMoment struct {
	state       *timeline.State
	compactions int
	settled     uint64
}

// covers reports whether the budget read for m still holds at the moment at.
func (m budgetMoment) covers(at budgetMoment) bool {
	return m.state == at.state && m.compactions == at.compactions && (at.settled == 0 || at.settled == m.settled)
}

// followBudget reads the segment budget while the Context page is open, only
// for a conversation that has segments. The last one known stands until the
// next arrives, and when that fails.
func (p *contextPage) followBudget() ui.Reader[int] {
	a, cv := p.a, p.cv
	shown := ui.NewSignal(cv.budget.tokens)
	var reading asking
	ui.OnCleanup(reading.drop)
	now := func() budgetMoment {
		at := budgetMoment{state: cv.state(), compactions: cv.state().Context().Compactions}
		if !at.state.Run().Running {
			at.settled = at.state.Head()
		}
		return at
	}
	ui.Watch(now, func(at, _ budgetMoment) {
		if len(at.state.Contents().Segments) == 0 || cv.budget.at.covers(at) {
			return
		}
		p.readBudget(reading.next(a.daemon), at, shown)
	})
	return shown
}

func (p *contextPage) readBudget(d *daemon, at budgetMoment, shown *ui.Signal[int]) {
	cv := p.cv
	fetch(d, func(daemon Backend, ctx context.Context) (record.Report, error) {
		return daemon.Context(ctx, cv.id)
	}, func(report record.Report, err error) {
		if err != nil || cv.live.Peek() != at.state {
			return
		}
		cv.budget = segmentBudget{at: at, tokens: report.SegmentBudgetTokens}
		shown.Set(report.SegmentBudgetTokens)
	})
}

// segmentsHeld shows what the active segments hold, beside their budget once
// it is known.
func segmentsHeld(held *timeline.Contents, budget ui.Reader[int]) {
	used := 0
	for _, segment := range held.Segments {
		used += segment.Tokens
	}
	if used == 0 {
		return
	}
	ui.DynamicOn(func() int { return held.Rate.Tokens(budget.Get()) }, func(most int) {
		if most <= 0 {
			label(tokensText(used))
			return
		}
		text := fineThousands(used) + " / " + fineThousands(most)
		ui.Row().Label("Segment budget "+text).Tooltip("The active segments and the most they may hold together before the oldest are merged. Recent messages are not part of it.").
			Style(s.Align(s.Center), s.Gap(gapTight), s.NoShrink(true)).Children(func() {
			label("Budget")
			ui.Row().Style(s.Width(segmentBudgetBar), s.Height(2*partsRound), s.Radius(partsRound), s.Background(colors.fill2)).Children(func() {
				ui.Box().Style(s.Width(segmentBudgetBar*min(1, float32(used)/float32(most))), s.Height(s.Fill), s.Radius(partsRound), s.Background(partSigns[partSegments].ink))
			})
			figures(text, colors.text2)
		})
	})
}
