package window

import (
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// conversations builds the list of conversations as the view arranges it:
// grouped, ordered and filtered by the person's choices, which the list
// follows at once. The list is virtual, so a person with thousands of
// conversations has only the rows in view made. The ages it shows follow the
// clock: tick changes as the next age under an hour changes, as a new result
// grows old, and as the day does.
func (b *sidebar) conversations() {
	tick := ui.NewSignal(0)
	b.followClock(tick)
	b.unfoldOpen()
	items := ui.NewMemoFunc(func() []sideItem { return b.sideLines(tick) }, slices.Equal)
	c := ui.Current()
	list := ui.List(items, func(it sideItem) string { return it.key }, func(it sideItem, r ui.ListRow) {
		b.order.takeGroups(r.Element(), it)
		b.sideRow(it, tick)
	})
	b.order.shown = items.Peek
	b.order.tall = func(it sideItem) float32 {
		return ui.Untrack(func() float32 { return b.fit.rowTall(c, it, b.fit.folds().others, tick) + sideRowGap })
	}
	b.order.tick = tick
	b.order.glide = func(m ui.Animation) { list.MoveAnimation(m) }
	b.order.takeUnder(list.Element)
	place := ui.NewScrollState()
	list.TrackScroll(place)
	fadeMore(list.Element, place, edgeFade)
	b.fit.drawn = list.ContentHeight
	b.fit.follow(list.Element, items, tick)
	list.Style(style.Grow(1), style.MinHeight(0), style.Padding(0, sidePad), style.Gap(sideRowGap)).
		ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: sidePad, ThumbWidth: sideThumbWidth}).
		OnPointerMove(func(_, _ float32) { b.hold.keep(c, items.Peek(), b.a.convs.sessions.Peek()) }).
		OnHover(func(in bool) {
			if !in {
				b.hold.release()
			}
		})
}

// sideThumbWidth is the width of the list's scroll bar thumb, in points. Its
// track is the room right of the cards, sidePad wide, so the thumb stands in
// that room and not over the cards' edge.
const sideThumbWidth = 4

// sideRowGap is the room between two lines of the list, in points.
const sideRowGap = 1

// sideLines is the lines of the list as the view and the clock say. A binding
// that calls it follows the Sessions, the view and the clock. The open
// conversation is read only while a filter is on, since only then does it
// change the lines.
func (b *sidebar) sideLines(tick *ui.Signal[int]) []sideItem {
	a := b.a
	tick.Get()
	p := a.prefs.Get()
	p.SideOrder = b.order.dirs()
	l := listing{prefs: p, places: a.spaces.places(), now: a.now(), hold: b.hold.held.Get()}
	if b.filtering() {
		l.keep = a.convs.selected.Get()
	}
	return arrange(a.convs.sessions.Get(), l)
}

// followClock moves tick on as the next age of a row under an hour changes, as
// a new result grows old, and as the day changes while the view counts days. It
// waits for nothing while there is none of these.
func (b *sidebar) followClock(tick *ui.Signal[int]) {
	a := b.a
	c := ui.Current()
	starts := ui.NewMemoFunc(a.convs.runStarts, slices.Equal[[]time.Time])
	cancel := func() {}
	ui.OnCleanup(func() { cancel() })
	ui.Watch(func() time.Time {
		tick.Get()
		now := a.now()
		wait, ok := nextChange(a.convs.sessions.Get(), now, a.prefs.Get())
		for _, at := range starts.Get() {
			if next, soon := nextMinute(at, now); soon && (!ok || next < wait) {
				wait, ok = next, true
			}
		}
		if !ok {
			return time.Time{}
		}
		return now.Add(wait)
	}, func(at, _ time.Time) {
		cancel()
		cancel = func() {}
		if at.IsZero() {
			return
		}
		cancel = c.After(at.Sub(a.now()), func() { bump(tick) })
	})
}

// openIn is the open conversation, the folder it works in, and how the list
// is grouped.
type openIn struct{ id, dir, group string }

// unfoldOpen unfolds the group of a conversation as it becomes the open one,
// and as the list is grouped another way: its folder, its day, or Pinned. A
// group the person folds after that stays folded.
func (b *sidebar) unfoldOpen() {
	a := b.a
	ui.Watch(func() openIn {
		s, _ := a.convs.session(a.convs.selected.Get())
		return openIn{s.ID, s.Workspace, viewGroup.value(a.prefs.Get())}
	}, func(in, _ openIn) {
		if in.id != "" {
			a.reveal(in.id)
		}
	})
}
