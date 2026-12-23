package window

import (
	"maps"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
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
	items := ui.NewMemoFunc(func() []sideItem { return placed(b.sideLines(tick)) }, sameSideItems)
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

// placed is the lines with each conversation named by its ID alone, so that its
// card stays made, and follows what it shows by itself, as its Session changes
// in the list.
func placed(items []sideItem) []sideItem {
	for i, it := range items {
		if it.kind == itemRow {
			items[i].row, items[i].first = contract.SessionInfo{ID: it.row.ID}, false
		}
	}
	return items
}

func sameSideItems(a, b []sideItem) bool {
	return slices.EqualFunc(a, b, sameSideItem)
}

type sideItemSnapshot struct {
	kind             itemKind
	key, sub         string
	pinned           bool
	path, name, near string
	grouped          bool
	space            string
	folded           bool
	tally            stateTally
	day              string
	count            int
	first            bool
	id, title, ws    string
	parent, model    string
	effort           string
	created, updated time.Time
	messages         int
	running          bool
	last             *contract.LastRun
}

func sameSideItem(a, b sideItem) bool {
	if !maps.Equal(a.row.Metadata, b.row.Metadata) {
		return false
	}
	return sideItemOf(a) == sideItemOf(b)
}

func sideItemOf(it sideItem) sideItemSnapshot {
	return sideItemSnapshot{
		kind: it.kind, key: it.key, sub: it.sub, pinned: it.pinned,
		path: it.path, name: it.name, near: it.near, space: it.space, grouped: it.grouped,
		folded: it.folded, tally: it.tally, day: it.day, count: it.count, first: it.first,
		id: it.row.ID, title: it.row.Title, ws: it.row.Workspace,
		parent: it.row.Parent, model: it.row.Model, effort: it.row.Effort,
		created: it.row.CreatedAt, updated: it.row.UpdatedAt,
		messages: it.row.Messages, running: it.row.Running, last: it.row.Last,
	}
}

// sideLines is the lines of the list as the view and the clock say. A binding
// that calls it follows the Sessions, the view and the clock. The open
// conversation is read only while a filter is on, since only then does it
// change the lines.
func (b *sidebar) sideLines(tick *ui.Signal[int]) []sideItem {
	a := b.a
	tick.Get()
	p := a.prefs.Get()
	l := listing{group: viewGroup.value(p), sort: viewSort.value(p), show: viewShow.value(p), now: a.cfg.Now(), home: a.cfg.Home, folded: foldedSet(p.Folded), order: b.order.dirs(), seen: p, spaces: a.spaces.list.Get().Workspaces,
		days: p.Days, pinned: p.Pinned, pinnedFolded: p.PinnedFolded, hold: b.hold.held.Get()}
	if l.show != showAll {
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
		now := a.cfg.Now()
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
		cancel = c.After(at.Sub(a.cfg.Now()), func() { tick.Set(tick.Peek() + 1) })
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
