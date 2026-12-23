package window

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// costView is the state of the expanded Cost view, which starts anew each time
// the view opens.
type costView struct {
	kit

	now   clock
	usage *usage
	cv    *conversation

	// cursor is on a request by its place, from 1. The charts and the list
	// share it.
	cursor *trendPointer[int]
	// open is the place of the request that is unfolded, 0 for none, and shown
	// the last one to bring into view.
	open  *ui.Signal[int]
	shown *ui.Signal[costReveal]
	// highest says the list has the highest amount first, tools that the tool
	// results are unfolded, and notes that the notes are open.
	highest, tools, notes *ui.Signal[bool]

	series *ui.Memo[*costSeries]
	plot   *ui.Memo[*costPlot]
	order  *ui.Memo[[]int]
	form   *ui.Memo[costForm]
}

// costReveal asks to bring a request into view. turn tells two asks for the same
// one apart.
type costReveal struct{ place, turn int }

// costForm is what the parts of the view are arranged by, apart from the room:
// whether the amounts are dollars, and whether a request wrote to the cache.
type costForm struct{ priced, writes bool }

func newCostView(k kit, d *daemon, now clock, u *usage, cv *conversation) *costView {
	v := &costView{
		kit: k, now: now, usage: u, cv: cv, series: u.cost,
		open: ui.NewSignal(0), shown: ui.NewSignal(costReveal{}),
		highest: ui.NewSignal(false), tools: ui.NewSignal(false), notes: ui.NewSignal(false),
	}
	v.plot = ui.NewMemo(func() *costPlot { return newCostPlot(v.series.Get()) })
	v.order = ui.NewMemoFunc(func() []int {
		if v.highest.Get() {
			return v.series.Get().highestFirst()
		}
		return v.series.Get().newestFirst()
	}, nil)
	v.form = ui.NewMemo(func() costForm {
		series := v.series.Get()
		return costForm{series.priced, series.tokens[tokenWrite] > 0}
	})
	followHelpers(d, cv, func() int { return len(v.series.Get().requests) })
	v.cursor = newTrendPointer(func(place int) bool { return v.series.Get().holds(place) })
	return v
}

// under is the request under the cursor, and false while it is on none.
func (v *costView) under() (costRequest, bool) {
	place, held := v.cursor.at()
	return v.series.Get().at(place), held
}

// step moves the cursor by one request, from the last while it is on none, and
// pins it. A request that is unfolded folds.
func (v *costView) step(by int) {
	if v.empty() {
		return
	}
	at, _ := v.cursor.peek()
	v.open.Set(0)
	v.cursor.pin(v.plot.Peek().step(at, by))
}

// toggle unfolds the request at a place and keeps the cursor on it, or lets it
// go when it is the one unfolded.
func (v *costView) toggle(place int) {
	if v.open.Peek() == place {
		v.release()
		v.cursor.move(place)
		return
	}
	v.unfold(place)
}

// unfold unfolds the request at a place, keeps the cursor on it and brings it
// into view.
func (v *costView) unfold(place int) {
	v.cursor.pin(place)
	v.open.Set(place)
	v.reveal(place)
}

// reveal has the list scroll to a request, also to the one it went to last.
func (v *costView) reveal(place int) {
	v.shown.Set(costReveal{place, v.shown.Peek().turn + 1})
}

// release lets a pinned cursor go and folds its request.
func (v *costView) release() bool {
	v.open.Set(0)
	return v.cursor.release()
}

// enter unfolds or folds the request under the cursor.
func (v *costView) enter() {
	if place, held := v.cursor.peek(); held {
		v.toggle(place)
	}
}

// sort turns the order of the list, and shows the unfolded request in it, or the
// first one.
func (v *costView) sort() {
	v.highest.Set(!v.highest.Peek())
	if place := v.open.Peek(); place != 0 {
		v.reveal(place)
		return
	}
	v.reveal(v.order.Peek()[0])
}

// dismiss closes the notes, or else lets the cursor go, and reports whether
// there was anything to close.
func (v *costView) dismiss() bool {
	if v.notes.Peek() {
		v.notes.Set(false)
		return true
	}
	return v.release()
}

// name is what triggered a request.
func (v *costView) name(r costRequest) requestName {
	return costNameOf(v.cv.live.Peek().Items(), r)
}

// sum is what the heading of the whole says: the amount up to the request under
// the cursor, or the total.
func (v *costView) sum() string {
	series := v.series.Get()
	if r, on := v.under(); on {
		return series.text(r.sum)
	}
	return series.text(series.total)
}

// moment says that the sum runs, and up to when.
func (v *costView) moment() string {
	const running = "Cumulative"
	if r, on := v.under(); on {
		return running + " · " + v.series.Get().clock(r, v.now)
	}
	return running
}

// one is what the heading of the bars says: the amount of the request under the
// cursor, and named what triggered it.
func (v *costView) one() string {
	if r, on := v.under(); on {
		return v.series.Get().text(r.amount)
	}
	return ""
}

// named is what triggered the request under the cursor.
func (v *costView) named() string {
	if r, on := v.under(); on {
		return v.name(r).title
	}
	return ""
}

// spoken says the cursor to assistive technology.
func (v *costView) spoken() string {
	series := v.series.Get()
	unit := ""
	if !series.priced {
		unit = " tokens"
	}
	r, on := v.under()
	if !on {
		return "Total " + v.sum() + unit
	}
	place, _ := v.cursor.at()
	parts := []string{fmt.Sprintf("Request %d of %d: %s", place, len(series.requests), v.name(r).title), v.one() + unit}
	for _, kind := range series.kinds() {
		parts = append(parts, tokenSigns[kind].word()+" "+series.text(r.amounts[kind]))
	}
	parts = append(parts, "cumulative "+v.sum())
	for _, content := range series.contents {
		parts = append(parts, strings.ToLower(content.name)+" "+series.text(r.contents[content.kind]))
	}
	return strings.Join(parts, ", ")
}
