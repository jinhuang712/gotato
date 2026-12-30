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
// conversations has only the rows in view made. The details follow the
// clock: tick changes as a date or a running time changes, as a
// new result grows old, and as the day does.
func (b *sidebar) conversations() {
	tick := ui.NewSignal(0)
	b.followClock(tick)
	b.unfoldOpen()
	items := ui.NewMemoFunc(func() []sideItem { return b.sideLines(tick) }, slices.Equal)
	// [IMPORTANT] the list makes a line anew as it changes, and the keyboard then leaves it. A header follows its group's fold by itself, and its line stays.
	lines := ui.NewMemoFunc(func() []sideItem {
		lines := slices.Clone(items.Get())
		for i := range lines {
			lines[i].groupFold = groupFold{}
		}
		return lines
	}, slices.Equal)
	starts := ui.NewMemoFunc(func() []string { return sectionStarts(items.Get()) }, slices.Equal)
	toolbarLine(starts)
	c := ui.Current()
	list := ui.List(lines, func(it sideItem) string { return it.key }, func(it sideItem, r ui.ListRow) {
		b.order.takeGroups(r.Element(), it)
		// The header of a lifted group hides alone, so the line stays in the gap.
		sectionLine(it.lineTop()).Hidden(func() bool { return slices.Index(starts.Get(), it.key) <= 0 })
		if !it.heads() {
			b.sideRow(it, tick)
			return
		}
		ui.DynamicOn(func() groupFold { return groupFoldOf(items.Get(), it.key) }, func(now groupFold) {
			it.groupFold = now
			b.sideHead(it)
		})
	})
	b.order.list = orderedList{shown: items.Peek, tick: tick, tall: func(it sideItem) float32 {
		return ui.Untrack(func() float32 { return b.fit.rowTall(c, it, b.fit.folds().of(it), tick) + sideRowGap })
	}, glide: func(m ui.Animation) { list.MoveAnimation(m) }}
	place := ui.NewScrollState()
	list.TrackScroll(place)
	b.order.takeBackground(list.Element, place)
	fadeMore(list.Element, place, edgeFade)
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

// groupFoldOf is how the group of the header key stands among the lines.
func groupFoldOf(lines []sideItem, key string) groupFold {
	if i := slices.IndexFunc(lines, func(it sideItem) bool { return it.key == key }); i >= 0 {
		return lines[i].groupFold
	}
	return groupFold{}
}

// sideThumbWidth is the width of the list's scroll bar thumb, in points. Its
// track is the room right of the cards, sidePad wide, so the thumb stands in
// that room and not over the cards' edge.
const sideThumbWidth = 4

// sideLines is the lines of the list as the view and the clock say. A binding
// that calls it follows the Sessions, the view and the clock. The open
// conversation is read only while a filter is on or the list is grouped by date,
// since only then does it change the lines.
func (b *sidebar) sideLines(tick *ui.Signal[int]) []sideItem {
	a := b.a
	tick.Get()
	p := b.folds.shown()
	p.SideOrder = b.order.dirs()
	l := listing{prefs: p, places: a.spaces.places(), now: a.now(), hold: b.hold.held.Get()}
	if b.filtering() || viewGroup.value(p) == groupDate {
		l.keep = a.convs.selected.Get()
	}
	return arrange(a.convs.sessions.Get(), l)
}

// followClock schedules one wake-up for dates, elapsed minutes and expiring results.
func (b *sidebar) followClock(tick *ui.Signal[int]) {
	a := b.a
	c := ui.Current()
	starts := ui.NewMemoFunc(func() []time.Time {
		if a.prefs.Get().sideDetails()&showElapsed == 0 {
			return nil
		}
		return a.convs.runStarts()
	}, slices.Equal[[]time.Time])
	var wait pause
	ui.OnCleanup(wait.end)
	ui.Watch(func() time.Time {
		tick.Get()
		return a.nextSideTick(starts.Get())
	}, func(at, _ time.Time) {
		wait.end()
		if !at.IsZero() {
			wait.after(c, at.Sub(a.now()), func() { bump(tick) })
		}
	})
}

func (a *App) nextSideTick(starts []time.Time) time.Time {
	now := a.now()
	wait, ok := nextChange(a.convs.sessions.Get(), now, a.prefs.Get())
	for _, at := range starts {
		if next := untilAgeChange(now.Sub(at)); !ok || next < wait {
			wait, ok = next, true
		}
	}
	if !ok {
		return time.Time{}
	}
	return now.Add(wait)
}

// openIn is the open conversation, and the folder it works in.
type openIn struct{ id, dir string }

// unfoldOpen unfolds the group of a conversation as it becomes the open one: its
// folder, its day, or Pinned. A group the person folds after that stays folded,
// also as the list is grouped or filtered another way.
func (b *sidebar) unfoldOpen() {
	a := b.a
	ui.Watch(func() openIn {
		s, _ := a.convs.session(a.convs.selected.Get())
		return openIn{s.ID, s.Workspace}
	}, func(in, _ openIn) {
		if in.id != "" {
			a.reveal(in.id)
		}
	})
}
