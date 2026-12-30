package window

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

const (
	// besideGap is the room between a mark that hangs beside a line and the line's
	// text. Both fit in the room of dockPad left of the reading column.
	besideGap = 7
	// markFade is how long the mark of a line that stops takes to go out.
	markFade = 140 * time.Millisecond
)

// markAt is a place in the stream where a mark can move: the line of an item in
// the live work of row, or the header of that work when item is empty. The zero
// markAt is nowhere.
type markAt struct {
	row, item string
	// rolled tells the one line of brief work from the same call in the fold.
	rolled bool
}

// moves reports whether the mark at a place is the one that moves. A binding
// that calls it follows the live work.
func (v *streamView) moves(at markAt) bool { return at != markAt{} && v.moving.Get() == at }

// movingMark is where the one moving mark of the stream is: at the last call
// that runs of those that show, or at a thought being written. The header
// moves only at the start of a Run. A row that leaves still shows its header
// and its items while the next one is live, so a place names its row too.
func (a *App) movingMark(v *streamView) markAt {
	rows := v.index.Get().rows
	live := slices.IndexFunc(rows, func(r streamRow) bool { return r.live })
	if live < 0 {
		return markAt{}
	}
	key, work := rows[live].key(), rows[live].work
	rolls, runs := a.rolls(v.cv, key), toolRuns
	if rolls {
		shown := newestRecapped(work)
		runs = func(it *timeline.Item) bool { return it.ID == shown && toolRuns(it) }
	}
	at := lastFunc(work, runs)
	if at < 0 && !rolls {
		at = lastFunc(work, thinks)
	}
	if at >= 0 {
		return markAt{row: key, item: work[at].ID, rolled: rolls}
	}
	// The list alone can say a Run is in flight before its history arrives.
	if id := v.cv.run().ID; id != "" && id != v.cv.lastModelRun && v.cv.doing() == wordWorking {
		return markAt{row: key}
	}
	return markAt{}
}

// thinks reports whether an item is a thought still being written.
func thinks(it *timeline.Item) bool { return it.Kind == timeline.ItemThinking && it.Streaming }

// fadingMark is the mark of a line that goes out where it stopped, and when it
// stopped. The zero one is none.
type fadingMark struct {
	at    markAt
	since time.Time
}

// fadeMarks lets the mark of a line go out once it stops, unless that of another
// line takes over at once: two marks never show together. With the system's Reduce
// Motion on there is none to go out.
func (v *streamView) fadeMarks() {
	type moving struct {
		line  markAt
		still bool
	}
	prefs := ui.Current().Preferences
	ui.Watch(func() moving {
		at := v.moving.Get()
		if at.item == "" {
			at = markAt{}
		}
		return moving{at, prefs().ReduceMotion}
	}, func(now, was moving) {
		var fade fadingMark
		if was.line != (markAt{}) && now == (moving{}) {
			c := ui.Current()
			fade = fadingMark{was.line, c.Now()}
			ui.OnCleanup(c.After(markFade, func() { v.fading.Set(fadingMark{}) }))
		}
		v.fading.Set(fade)
	})
}

// besideLine builds the mark of the line at, as a child of that line. It hangs in
// the room left of the reading column, so that the line stands where it does with
// no mark, and is there only while it moves or goes out.
func besideLine(v *streamView, at markAt, m *markMotion) {
	hung := func() ui.Element {
		return ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Left(-besideGap-toolIconSize), s.Top((toolRow-toolIconSize)/2), s.Width(toolIconSize), s.Height(toolIconSize))
	}
	ui.Show(func() bool { return v.moves(at) }, func() { hung().Draw(m.draw) }, func() {
		ui.Show(func() bool { return at != markAt{} && v.fading.Get().at == at }, func() {
			hung().Draw(v.fading.Peek().drawOut(m))
		})
	})
}

// headerMark puts the opening mark after the timer and any chevron. A last
// line of the preceding Run can still be fading out.
func headerMark(v *streamView, row string) {
	ui.Show(func() bool { return v.moves(markAt{row: row}) && v.fading.Get() == fadingMark{} }, func() {
		ui.Box().Style(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true), s.AlignSelf(s.Center)).Draw(motionWorking.draw)
	})
}

// drawOut paints a mark of the motion m as it stood when it stopped, fainter in
// each frame. As one that moves, it asks for no frame while it is out of view.
func (f fadingMark) drawOut(m *markMotion) func(p *ui.Painter, r ui.Rect) {
	stopped := m.at(f.since)
	return func(p *ui.Painter, r ui.Rect) {
		left := 1 - float64(p.Now().Sub(f.since))/float64(markFade)
		if left <= 0 || r.Intersect(p.Visible()).Empty() {
			return
		}
		p.AnimationFrame()
		stopped.draw(p, r, left*left)
	}
}
