package window

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// The two ways to space the replies along the axis, in the order of their
// control.
const (
	axisReply = iota
	axisTime
)

// speedLines says which reference lines of a chart show.
type speedLines struct{ average, median *ui.Signal[bool] }

// speedView is the state of the expanded Speed view, which starts anew each
// time the view opens.
type speedView struct {
	now   clock
	usage *usage

	// axis is what the charts go by, replies or time, and window the part of the
	// session they show. lines says which reference lines each has.
	axis   *ui.Signal[int]
	window *ui.Signal[speedWindow]
	cursor *trendPointer[speedPick]
	lines  [speedMetrics]speedLines
	// period, gaps and notes say which panels are open.
	period, gaps, notes *ui.Signal[bool]

	// series is every reply, shown the part of it in the window, plot what the
	// charts draw of that, and pick what the cursor is on.
	series *ui.Memo[*speedSeries]
	shown  *ui.Memo[*speedShown]
	plot   *ui.Memo[*speedPlot]
	pick   *ui.Memo[speedPick]
}

func newSpeedView(now clock, u *usage) *speedView {
	v := &speedView{
		now: now, usage: u, axis: ui.NewSignal(axisReply), window: ui.NewSignal(speedWindow{}), series: u.speed,
		period: ui.NewSignal(false), gaps: ui.NewSignal(false), notes: ui.NewSignal(false),
	}
	for m := range v.lines {
		v.lines[m] = speedLines{ui.NewSignal(true), ui.NewSignal(true)}
	}
	v.shown = ui.NewMemo(func() *speedShown { return v.series.Get().within(v.window.Get()) })
	v.plot = ui.NewMemo(func() *speedPlot { return newSpeedPlot(v.shown.Get(), v.axis.Get()) })
	v.cursor = newTrendPointer(func(at speedPick) bool { return v.plot.Get().holds(at) })
	v.pick = ui.NewMemo(func() speedPick {
		if at, held := v.cursor.at(); held {
			return at
		}
		return v.plot.Get().latest()
	})
	return v
}

// step moves the cursor by one reply and pins it.
func (v *speedView) step(by int) {
	if v.empty() {
		return
	}
	v.cursor.pin(v.plot.Peek().step(v.pick.Peek(), by))
}

// unmeasured reports whether no reply of the conversation ended yet.
func (v *speedView) unmeasured() bool { return len(v.series.Get().samples) == 0 }

// empty reports whether no reply started in the window.
func (v *speedView) empty() bool { return len(v.shown.Get().replies()) == 0 }

// listed reports whether the list of the compaction gaps shows.
func (v *speedView) listed() bool { return v.gaps.Get() && !v.empty() }

// dismiss closes the open panel, or lets a pinned cursor go. It reports false
// when there is neither.
func (v *speedView) dismiss() bool {
	switch {
	case v.period.Peek():
		v.period.Set(false)
	case ui.Untrack(v.listed):
		v.gaps.Set(false)
	case v.notes.Peek():
		v.notes.Set(false)
	default:
		return v.cursor.release()
	}
	return true
}

// reading is what the heading of a chart says: the measure of the reply under
// the cursor, or of the latest one.
func (v *speedView) reading(m speedMetric) string {
	at := v.pick.Get()
	if at.kind != pickReply {
		return notKnown
	}
	return metricText(m, v.series.Get().samples[at.index].value[m])
}

// spoken says the cursor to assistive technology.
func (v *speedView) spoken() string {
	at := v.pick.Get()
	switch at.kind {
	case pickReply:
		n := v.series.Get().samples[at.index].turn.Number
		return fmt.Sprintf("Reply %d: %s tok/s, first token %s s", n, v.reading(speedRate), v.reading(speedDelay))
	case pickGap:
		return "Compaction gap " + v.gapLength(at.index)
	}
	return ""
}

// gapLength is how long a gap lasts inside the window, or nothing when its
// times are not known.
func (v *speedView) gapLength(gap int) string {
	shown := v.shown.Get()
	if !shown.timed {
		return ""
	}
	return gapText(shown.inside(shown.gaps[gap]))
}
