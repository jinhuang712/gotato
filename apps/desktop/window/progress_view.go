package window

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The two parts of the expanded progress, in the order of its segmented control.
const (
	progressCurrent = iota
	progressHistory
	progressParts
)

// progressView is the state of the expanded progress, which starts anew each
// time the view opens: on the present plan, or on the earlier ones when there is
// no present one.
type progressView struct {
	a      *App
	report *ui.Memo[plan]
	plans  *ui.Memo[[]timeline.Plan]
	// now is the time that the days of the plans are counted from.
	now ui.Reader[time.Time]
	// part is the part shown, and open the Number of the plan that is open in
	// each, 0 for none.
	part *ui.Signal[int]
	open [progressParts]*ui.Signal[uint64]
}

func (a *App) newProgressView() *progressView {
	v := &progressView{
		a: a, report: ui.NewMemoFunc(a.plan, samePlan), plans: ui.NewMemoFunc(a.earlierPlans, samePlans),
		now: a.followDay(), part: ui.NewSignal(progressCurrent),
	}
	for i := range v.open {
		v.open[i] = ui.NewSignal(uint64(0))
	}
	if ui.Untrack(a.planCleared) {
		v.part.Set(progressHistory)
	}
	return v
}

// samePlans tells lists of earlier plans apart by when each started and was last
// reported, after which it does not change.
func samePlans(x, y []timeline.Plan) bool {
	return slices.EqualFunc(x, y, func(p, q timeline.Plan) bool { return p.Number == q.Number && p.At.Equal(q.At) })
}

// followDay is the present time as of the last midnight that passed.
func (a *App) followDay() ui.Reader[time.Time] {
	c := ui.Current()
	now := ui.NewSignal(a.cfg.Now())
	cancel := func() {}
	ui.OnCleanup(func() { cancel() })
	var wait func()
	wait = func() {
		cancel = c.After(untilMidnight(a.cfg.Now()), func() {
			now.Set(a.cfg.Now())
			wait()
		})
	}
	wait()
	return now
}

func (v *progressView) inHistory() bool { return v.part.Get() == progressHistory }

func (v *progressView) notesButton() {}

// dismiss closes the open plan, and then the history.
func (v *progressView) dismiss() bool {
	part := v.part.Peek()
	if open := v.open[part]; open.Peek() != 0 {
		open.Set(0)
		return true
	}
	if part == progressHistory && !ui.Untrack(v.a.planCleared) {
		v.part.Set(progressCurrent)
		return true
	}
	return false
}

// page builds both parts. The present plan stays made under the history, so that
// it keeps its scroll place.
func (v *progressView) page() {
	scrolled(ui.ScrollView().Hidden(v.inHistory), v.current)
	ui.Show(v.inHistory, func() { scrolled(ui.ScrollView(), v.history) })
}

// scrolled builds a part of the view in a pane, which it is given the scroll
// place of.
func scrolled(pane ui.Element, build func(place *ui.ScrollState, width func() float32)) {
	place := ui.NewScrollState()
	pane.TrackScroll(place).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		column := ui.Column().Style(inspectionColumn)
		size := column.Size()
		column.Children(func() { build(place, func() float32 { return size.Get().Width }) })
	})
}

// current builds the present plan and the newest of the earlier ones.
func (v *progressView) current(place *ui.ScrollState, width func() float32) {
	top := v.a.planPage(v.report).Size()
	list := v.list(progressCurrent, width)
	v.keepsPlace(place, list, func(i int) float32 { return top.Get().Height + float32(i)*earlierRow })
	ui.Show(func() bool { return len(v.plans.Get()) > 0 }, func() { v.earlier(list) })
}

// keepsPlace has the open plan of a part stay where it is in the pane as what
// stands over it grows or shrinks, as far as the pane scrolls. over is the height of all that stands over
// the plan at a place, apart from what never changes.
func (v *progressView) keepsPlace(place *ui.ScrollState, list planList, over func(at int) float32) {
	type spot struct {
		plan uint64
		over float32
	}
	ui.Watch(func() spot {
		at := slices.IndexFunc(v.plans.Get(), func(p timeline.Plan) bool { return p.Number == list.open.Get() })
		if at < 0 {
			return spot{}
		}
		return spot{list.open.Get(), over(at)}
	}, func(is, was spot) {
		if is.plan != 0 && is.plan == was.plan {
			place.ScrollTo(0, place.Y()+is.over-was.over)
		}
	})
}
