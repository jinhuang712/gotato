package window

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// rollMotion is how the one line of live work at the brief level rolls up to
// the next call: as fast as a fold opens, so it reads as one move.
var rollMotion = ui.Animation{Duration: foldTime, Ease: ui.EaseOut}

// briefLine builds the one line of live work at the brief level, under the
// line that says the Run goes on, unless the person unfolded the work. As the
// Run ends it folds away, rather than vanish.
func (a *App) briefLine(v *streamView, key string, row func() streamRow) {
	stays := ui.AnimateTo(func() float32 {
		if row().live {
			return 1
		}
		return 0
	}, foldMotion)
	shows := func() bool {
		return a.detail() == detailBrief && !v.cv.open.Has(key) && stays.Get() > 0 && (newestRecapped(row().work) != "" || newestCompaction(row().work) != nil)
	}
	ui.Show(shows, func() {
		ui.Column().Style(style.Overflow(style.ClipY), style.Dynamic(func() style.Attr {
			if at := stays.Get(); at < 1 {
				return style.Of(style.Height(toolRow * at))
			}
			return style.Attr{}
		})).Children(func() {
			ui.DynamicOn(func() string { return compactionID(newestCompaction(row().work)) }, func(id string) {
				if id == "" {
					a.rollLine(v, key, row)
					return
				}
				a.briefCompaction(v, itemsByID(ui.Untrack(row).work, id)[0])
			})
		})
	})
}

// briefOver is the room over and under a compaction that takes the place of a call
// at the brief level.
const briefOver = (toolRow - compactionTall) / 2.0

// briefCompaction builds the compaction that came after the last call, in the
// room of the line of that call.
func (a *App) briefCompaction(v *streamView, it *timeline.Item) {
	ui.Column().Style(style.Padding(briefOver, 0)).Children(func() { a.item(v, it, markAt{}) })
}

// newestCompaction is the last compaction of work when no call came after it, and
// nil for none.
func newestCompaction(work []*timeline.Item) *timeline.Item {
	at := lastFunc(work, func(it *timeline.Item) bool {
		return it.Kind == timeline.ItemCompaction || it.Kind == timeline.ItemTool
	})
	if at < 0 || work[at].Kind == timeline.ItemTool {
		return nil
	}
	return work[at]
}

// compactionUnder reports whether a compaction is the first line under the header of
// the live work of the row key.
func (a *App) compactionUnder(cv *conversation, key string, work []*timeline.Item) bool {
	if a.rolls(cv, key) {
		return newestCompaction(work) != nil
	}
	return len(work) > 0 && work[0].Kind == timeline.ItemCompaction
}

// compactionID is the ID of a compaction, or "" for none.
func compactionID(it *timeline.Item) string {
	if it == nil {
		return ""
	}
	return it.ID
}

// rollLine builds the one line that live work shows at the brief level: the
// newest call that carries a tool call recap, which rolls up over the one
// before as it comes. With the system's Reduce Motion on it takes its place
// at once.
func (a *App) rollLine(v *streamView, key string, row func() streamRow) {
	newest := func() string { return newestRecapped(row().work) }
	r := newRoll(ui.Untrack(newest))
	reduce := ui.Current().Preferences
	ui.Watch(newest, func(to, _ string) {
		if reduce().ReduceMotion {
			r.jumpTo(to)
			return
		}
		r.rollTo(to)
	})
	// The two lines lie over each other, each a whole line high, and move
	// apart by a line as the roll goes: the one before up and out, the
	// newest up from under it.
	ui.ZStack().Key("roll").Style(style.Height(toolRow), style.Width(style.Fill), style.Justify(style.Start), style.Overflow(style.ClipY)).Children(func() {
		ui.For(func() []*timeline.Item { return r.lines(row().work) }, func(it *timeline.Item) string { return it.ID }, func(it *timeline.Item) {
			ui.Row().Style(style.Height(toolRow), style.Width(style.Fill), style.Dynamic(func() style.Attr { return r.offset(it.ID) })).Children(func() {
				a.toolWords(v, it.ID, it.Tool, func() bool { return false }, markAt{row: key, item: it.ID, rolled: true})
			})
		})
	})
}

// roll is the one line of live brief work as it rolls: the call it shows, the
// one it rolls away from, and how far the roll has gone, 1 once it is over.
type roll struct {
	cur, prev *ui.Signal[string]
	rolled    *ui.Animated
}

// newRoll is a roll that shows the call id, still.
func newRoll(id string) *roll {
	return &roll{cur: ui.NewSignal(id), prev: ui.NewSignal(""), rolled: ui.NewAnimated(1, rollMotion)}
}

// rollTo rolls the line to the call id.
func (r *roll) rollTo(id string) {
	if r.swap(id) {
		r.rolled.Jump(0)
		r.rolled.Set(1)
	}
}

// jumpTo shows the call id at once.
func (r *roll) jumpTo(id string) {
	r.swap(id)
	r.rolled.Jump(1)
}

// swap makes the call id the one the line shows, and the one it showed the
// one it leaves; it reports false when the line shows id already.
func (r *roll) swap(id string) bool {
	if id == r.cur.Peek() {
		return false
	}
	r.prev.Set(r.cur.Peek())
	r.cur.Set(id)
	return true
}

// rolling reports whether the line is on its way from one call to the next.
func (r *roll) rolling() bool { return r.prev.Get() != "" && r.rolled.Get() < 1 }

// lines are the items of work the line shows: the call it rolls away from and
// the one it rolls to, or the one it shows.
func (r *roll) lines(work []*timeline.Item) []*timeline.Item {
	if r.rolling() {
		return itemsByID(work, r.prev.Get(), r.cur.Get())
	}
	return itemsByID(work, r.cur.Get())
}

// offset is how far the call id has moved from its place as the line rolls:
// the one before up by as much as the roll has gone, the newest up from a
// line under its place.
func (r *roll) offset(id string) style.Attr {
	if !r.rolling() {
		return style.Attr{}
	}
	at := r.rolled.Get()
	if id == r.prev.Get() {
		return style.Of(style.Translate(0, -toolRow*at))
	}
	return style.Of(style.Translate(0, toolRow*(1-at)))
}

// newestRecapped is the id of the newest call of work that carries a tool
// call recap, or of its newest call when none of them does; it is empty when
// the work holds no call yet. A sub-agent has its card under the line. A batch
// of calls shares the recap of its first, so the line stands still while the rest
// of the batch runs.
func newestRecapped(work []*timeline.Item) string {
	newest := ""
	for _, it := range slices.Backward(work) {
		if it.Kind != timeline.ItemTool || delegates(it) {
			continue
		}
		if toolRecap(it.Tool) != "" {
			return it.ID
		}
		if newest == "" {
			newest = it.ID
		}
	}
	return newest
}

// itemsByID is the items of work with the ids given, in the order given.
func itemsByID(work []*timeline.Item, ids ...string) []*timeline.Item {
	var items []*timeline.Item
	for _, id := range ids {
		for _, it := range work {
			if it.ID == id {
				items = append(items, it)
				break
			}
		}
	}
	return items
}
