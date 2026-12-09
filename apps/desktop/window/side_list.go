package window

import (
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
// clock: tick changes as the next age under an hour changes and as a new result
// grows old, and today as the day does.
func (a *App) conversations() {
	tick, today := ui.NewSignal(0), ui.NewSignal(civilDay(a.cfg.Now()))
	a.followClock(tick, today)
	a.unfoldOpen()
	items := ui.NewMemoFunc(func() []sideItem { return placed(a.sideLines(today)) }, slices.Equal[[]sideItem])
	ui.List(items, func(it sideItem) string { return it.key }, func(it sideItem, _ ui.ListRow) {
		a.sideRow(it, tick)
	}).Style(style.Grow(1), style.MinHeight(0), style.Padding(0, sidePad), style.Gap(1))
}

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

// sideLines is the lines of the list as the view and the clock say. A binding
// that calls it follows the Sessions, the view and the day. The open
// conversation is read only while a filter is on, since only then does it
// change the lines.
func (a *App) sideLines(today *ui.Signal[int]) []sideItem {
	today.Get()
	p := a.prefs.Get()
	l := listing{group: viewGroup.value(p), sort: viewSort.value(p), show: viewShow.value(p), now: a.cfg.Now(), home: a.cfg.Home, folded: foldedSet(p.Folded), spaces: a.spaces.list.Get().Workspaces}
	if l.show != showAll {
		l.keep = a.selected.Get()
	}
	return arrange(a.sessions.Get(), l)
}

// followClock moves tick on as the next age of a row under an hour changes and
// as a new result grows old, and today as the day changes while the view counts
// days. It waits for nothing while there is none of these.
func (a *App) followClock(tick, today *ui.Signal[int]) {
	c := ui.Current()
	starts := ui.NewMemoFunc(a.runStarts, slices.Equal[[]time.Time])
	cancel := func() {}
	ui.OnCleanup(func() { cancel() })
	ui.Watch(func() time.Time {
		tick.Get()
		now := a.cfg.Now()
		wait, ok := nextChange(a.sessions.Get(), now, a.prefs.Get())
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
		cancel = c.After(at.Sub(a.cfg.Now()), func() {
			tick.Set(tick.Peek() + 1)
			today.Set(civilDay(a.cfg.Now()))
		})
	})
}

// openIn is the open conversation and the folder it works in.
type openIn struct{ id, dir string }

// unfoldOpen unfolds the group of a conversation as it becomes the open one.
// A group the person folds after that stays folded.
func (a *App) unfoldOpen() {
	ui.Watch(func() openIn {
		s, _ := a.session(a.selected.Get())
		return openIn{s.ID, folderOf(s, a.cfg.Home)}
	}, func(in, _ openIn) {
		if in.id != "" {
			a.unfold(in.dir)
		}
	})
}
