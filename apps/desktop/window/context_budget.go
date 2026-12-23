package window

import (
	"context"
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// segmentBudgetBar is the width of the bar that fills as the segments near
// their budget.
const segmentBudgetBar = 54

// segmentBudget is the most the active segments may hold together before the
// oldest are merged, as an inspection gave it. Zero is not known.
type segmentBudget struct {
	at     budgetMoment
	tokens int
}

// budgetMoment is what the budget was read for: the segments in force and,
// while no Run goes, the last Event. The budget is read again when a compaction
// changed the segments and when a Run settled, which can have been on another
// model, and never for an Event of a Run.
type budgetMoment struct {
	state   *timeline.State
	active  string
	settled uint64
}

// covers reports whether the budget read for m still holds at the moment at.
func (m budgetMoment) covers(at budgetMoment) bool {
	return m.state == at.state && m.active == at.active && (at.settled == 0 || at.settled == m.settled)
}

// followBudget reads the segment budget while the Context page is open, only
// for a conversation that has segments. The last one known stands until the
// next arrives, and when that fails.
func (p *contextPage) followBudget() ui.Reader[int] {
	a, cv := p.a, p.cv
	shown := ui.NewSignal(cv.budget.tokens)
	cancel := func() {}
	ui.OnCleanup(func() { cancel() })
	now := func() budgetMoment {
		cv.historyRevision()
		at := budgetMoment{state: cv.state(), active: fmt.Sprint(cv.history.active)}
		if !at.state.Run().Running {
			at.settled = at.state.Head()
		}
		return at
	}
	ui.Watch(now, func(at, _ budgetMoment) {
		if len(cv.history.active) == 0 || cv.budget.at.covers(at) || a.daemon.Backend == nil {
			return
		}
		cancel()
		ctx, stop := context.WithCancel(a.daemon.ctx)
		cancel = stop
		go p.readBudget(ctx, at, shown)
	})
	return shown
}

func (p *contextPage) readBudget(ctx context.Context, at budgetMoment, shown *ui.Signal[int]) {
	a, cv := p.a, p.cv
	report, err := a.daemon.Context(ctx, cv.id)
	if err != nil {
		return
	}
	a.daemon.post(func() {
		// [DATA-LOSS] a superseded reading cannot replace a newer one.
		if ctx.Err() != nil || cv.live.Peek() != at.state {
			return
		}
		cv.budget = segmentBudget{at: at, tokens: report.SegmentBudgetTokens}
		shown.Set(report.SegmentBudgetTokens)
	})
}

// segmentsHeld shows what the active segments hold, beside their budget once
// it is known.
func (p *contextPage) segmentsHeld(used int, budget ui.Reader[int]) {
	a := p.a
	if used == 0 {
		return
	}
	ui.DynamicOn(budget.Get, func(most int) {
		if most <= 0 {
			a.label(contextNumber(used) + " tokens")
			return
		}
		held := contextNumber(used) + " / " + contextNumber(most)
		ui.Row().Label("Segment budget "+held).Tooltip("The active segments and the most they may hold together before the oldest are merged. Recent messages are not part of it.").
			Style(s.Align(s.Center), s.Gap(gapTight), s.NoShrink(true)).Children(func() {
			a.label("Budget")
			ui.Row().Style(s.Width(segmentBudgetBar), s.Height(2*partsRound), s.Radius(partsRound), s.Background(a.look.fill2)).Children(func() {
				ui.Box().Style(s.Width(segmentBudgetBar*min(1, float32(used)/float32(most))), s.Height(s.Fill), s.Radius(partsRound), s.Background(a.look.parts[partSegments]))
			})
			a.figures(held, a.look.text2)
		})
	})
}
