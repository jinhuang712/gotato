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

// speedCursor is what the pointer or the arrow keys chose. A pinned one stays
// as the pointer moves on.
type speedCursor struct {
	speedPick
	pinned bool
}

// speedLines says which reference lines of a chart show.
type speedLines struct{ average, median *ui.Signal[bool] }

// speedView is the state of the expanded Speed view, which starts anew each
// time the view opens.
type speedView struct {
	a      *App
	axis   *ui.Signal[int]
	window *ui.Signal[speedWindow]
	cursor *ui.Signal[speedCursor]
	lines  [speedMetrics]speedLines
	// period, gaps and notes say which panels are open.
	period, gaps, notes *ui.Signal[bool]

	series *ui.Memo[*speedSeries]
	shown  *ui.Memo[*speedShown]
	plot   *ui.Memo[*speedPlot]
	pick   *ui.Memo[speedPick]
}

func (a *App) newSpeedView() *speedView {
	v := &speedView{
		a: a, axis: ui.NewSignal(axisReply), window: ui.NewSignal(speedWindow{}), cursor: ui.NewSignal(speedCursor{}),
		period: ui.NewSignal(false), gaps: ui.NewSignal(false), notes: ui.NewSignal(false),
	}
	for m := range v.lines {
		v.lines[m] = speedLines{ui.NewSignal(true), ui.NewSignal(true)}
	}
	v.series = ui.NewMemo(func() *speedSeries { return speedSeriesOf(a.usage.replies.Get()) })
	v.shown = ui.NewMemo(func() *speedShown { return v.series.Get().within(v.window.Get()) })
	v.plot = ui.NewMemo(func() *speedPlot { return newSpeedPlot(v.shown.Get(), v.axis.Get()) })
	v.pick = ui.NewMemo(func() speedPick {
		if at := v.cursor.Get().speedPick; v.plot.Get().holds(at) {
			return at
		}
		return v.plot.Get().latest()
	})
	return v
}

// pinned reports whether the cursor stays on something the window shows.
func (v *speedView) pinned() bool {
	at := v.cursor.Get()
	return at.pinned && v.plot.Get().holds(at.speedPick)
}

// point moves a cursor that is not pinned.
func (v *speedView) point(at speedPick) {
	if !ui.Untrack(v.pinned) {
		v.cursor.Set(speedCursor{speedPick: at})
	}
}

// pin leaves the cursor where a click put it. A second click there lets it go.
func (v *speedView) pin(at speedPick) {
	next := speedCursor{at, true}
	if v.cursor.Peek() == next {
		next.pinned = false
	}
	v.cursor.Set(next)
}

// step moves the cursor by one reply and pins it.
func (v *speedView) step(by int) {
	if v.empty() {
		return
	}
	v.cursor.Set(speedCursor{v.plot.Peek().step(v.pick.Peek(), by), true})
}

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
	case ui.Untrack(v.pinned):
		v.cursor.Set(speedCursor{})
	default:
		return false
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
