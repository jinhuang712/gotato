package window

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// whyUnknown is what the view says of a miss whose reason is not known.
const whyUnknown = "Cause unknown"

// kindNames name the kinds of input in the view.
var kindNames = [3]string{"Cache hit", "Cache write", "Not cached"}

// cacheView is the state of the expanded Cache view, which starts anew each time
// the view opens.
type cacheView struct {
	a *App
	// last is how many of the last replies show, 0 for all.
	last *ui.Signal[int]
	// cursor is on a reply by its number.
	cursor *trendPointer[int]
	// rings says whether the misses are marked on the curve, and menu, list and
	// notes which panels are open.
	rings, menu, list, notes *ui.Signal[bool]

	series *ui.Memo[*cacheSeries]
	shown  *ui.Memo[*cacheShown]
	plot   *ui.Memo[*cachePlot]
}

func (a *App) newCacheView() *cacheView {
	v := &cacheView{
		a: a, last: ui.NewSignal(0), rings: ui.NewSignal(true),
		menu: ui.NewSignal(false), list: ui.NewSignal(false), notes: ui.NewSignal(false),
	}
	v.series = ui.NewMemo(func() *cacheSeries { return a.cacheSeriesOf(a.usage.requests.Get()) })
	v.shown = ui.NewMemo(func() *cacheShown { return v.series.Get().within(v.last.Get()) })
	v.plot = ui.NewMemo(func() *cachePlot { return newCachePlot(v.shown.Get()) })
	v.cursor = newTrendPointer(func(number int) bool { return v.shown.Get().find(number) >= 0 })
	return v
}

// under is the reply under the cursor, and false while it is on none.
func (v *cacheView) under() (cacheReply, bool) {
	number, held := v.cursor.at()
	if !held {
		return cacheReply{}, false
	}
	shown := v.shown.Get()
	return shown.replies[shown.find(number)], true
}

// step moves the cursor by one reply, from the last while it is on none, and
// pins it.
func (v *cacheView) step(by int) {
	at, _ := v.cursor.peek()
	v.cursor.pin(v.plot.Peek().step(at, by))
}

func (v *cacheView) dismiss() bool {
	for _, open := range []*ui.Signal[bool]{v.menu, v.list, v.notes} {
		if open.Peek() {
			open.Set(false)
			return true
		}
	}
	return v.cursor.release()
}

// rateText writes a hit rate to a tenth of a percent.
func rateText(v float64) string { return fmt.Sprintf("%.1f%%", v*percent) }

// rate is what the heading of the hit rate says: that of the reply under the
// cursor, or of the whole range.
func (v *cacheView) rate() string {
	if r, on := v.under(); on {
		return rateText(r.rate())
	}
	return rateText(v.shown.Get().rate())
}

// input is what the heading of the input says: the tokens of the reply under the
// cursor.
func (v *cacheView) input() string {
	if r, on := v.under(); on {
		return grouped(int(r.turn.Usage.InputTokens))
	}
	return ""
}

// moment says when the reply under the cursor started, and why it missed.
func (v *cacheView) moment() string {
	r, on := v.under()
	if !on {
		return ""
	}
	clock := v.shown.Get().clock(r, v.a.zone())
	if r.missed {
		return clock + " · " + missText(r)
	}
	return clock
}

// missText is the reason of a miss, or that it is not known.
func missText(r cacheReply) string { return orDefault(r.why, whyUnknown) }

// clock writes when a reply started, with the day when the replies of the range
// started on more than one.
func (s *cacheShown) clock(r cacheReply, zone *time.Location) string {
	at := func(r cacheReply) time.Time { return r.turn.StartedAt.In(zone) }
	switch {
	case r.turn.StartedAt.IsZero():
		return notKnown
	case sameDay(at(s.replies[0]), at(s.replies[len(s.replies)-1])):
		return at(r).Format(clockLayout)
	}
	return at(r).Format(dayLayout + ", 15:04")
}

// spoken says the cursor to assistive technology.
func (v *cacheView) spoken() string {
	r, on := v.under()
	if !on {
		return "Hit rate " + v.rate()
	}
	parts := []string{fmt.Sprintf("Reply %d: hit rate %s", r.turn.Number, v.rate()), "total input " + v.input()}
	for _, kind := range v.series.Get().kinds() {
		parts = append(parts, strings.ToLower(kindNames[kind])+" "+grouped(int(r.kinds[kind].Tokens)))
	}
	if r.missed {
		parts = append(parts, "missed: "+missText(r))
	}
	return strings.Join(parts, ", ")
}
