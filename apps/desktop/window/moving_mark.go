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
	// Let a quick action finish as text alone. Only its mark waits.
	markDelay = 120 * time.Millisecond
	markFade  = 180 * time.Millisecond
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
func (v *streamView) moves(at markAt) bool {
	return at != markAt{} && v.moving.Get() == at && v.fading.Get() == (fadingMark{})
}

// movingMark is where the one moving mark of the stream is: at the last call
// that runs of those that show, or at a thought being written. The header
// moves only at the start of a Run. A row that leaves still shows its header
// and its items while the next one is live, so a place names its row too.
func (a *App) movingMark(v *streamView) markAt {
	rows := v.index.Get().rows
	live := len(rows) - 1
	for live >= 0 && !rows[live].live {
		live--
	}
	if live < 0 {
		return markAt{}
	}
	key, work := rows[live].key(), rows[live].work
	if a.rolls(v.cv, key) {
		shown := newestRecapped(work)
		if slices.ContainsFunc(work, func(it *timeline.Item) bool { return it.ID == shown && toolRuns(it) }) {
			return markAt{row: key, item: shown, rolled: true}
		}
	} else if at := lineAtWork(work); at >= 0 {
		return markAt{row: key, item: work[at].ID}
	}
	// The list alone can say a Run is in flight before its history arrives.
	if v.cv.run().Activity == timeline.ActivityCompacting {
		return markAt{} // The line of the compaction has a mark of its own.
	}
	if id := v.cv.run().ID; id != "" && id != v.cv.lastModelRun && v.cv.doing() == wordWorking {
		return markAt{row: key}
	}
	return markAt{}
}

// lineAtWork is the last of the calls of work that run, or else a thought being
// written, and -1 for none. The card of a sub-agent has a mark of its own.
func lineAtWork(work []*timeline.Item) int {
	at := lastFunc(work, func(it *timeline.Item) bool { return toolRuns(it) && !delegates(it) })
	if at < 0 {
		at = lastFunc(work, thinks)
	}
	return at
}

// thinks reports whether an item is a thought still being written.
func thinks(it *timeline.Item) bool { return it.Kind == timeline.ItemThinking && it.Streaming }

// fadingMark is the mark of a line that goes out where it stopped, and when it
// stopped. The zero one is none.
type fadingMark struct {
	at      markAt
	since   time.Time
	opacity float64
}

// markOpacity eases the mark in after the line has stayed active for a moment.
func markOpacity(age time.Duration) float64 {
	return ease(float64(age)/float64(markFade), 0, 1)
}

// fadeMarks lets the old mark finish fading before the next one lights up.
// A short call can come and go during that fade without interrupting it.
func (v *streamView) fadeMarks() {
	type moving struct {
		line  markAt
		still bool
	}
	c := ui.Current()
	ui.Watch(v.fading.Get, func(f, _ fadingMark) {
		if f.at.item != "" {
			ui.OnCleanup(c.After(markFade, func() { v.fading.Set(fadingMark{}) }))
		}
	})
	ui.Watch(func() moving {
		return moving{v.moving.Get(), c.Preferences().ReduceMotion}
	}, func(now, was moving) {
		if now.still {
			v.fading.Set(fadingMark{})
			return
		}
		v.handoffMark(was.line, now.line, c.Now())
	})
}

// handoffMark keeps the same item moving across a fold. For a new item,
// the wait for its mark overlaps the previous mark's fade.
func (v *streamView) handoffMark(was, now markAt, t time.Time) {
	if was.item != "" {
		if was.item == now.item {
			return
		}
		if opacity := markOpacity(t.Sub(v.markIn)); opacity > 0 {
			v.fading.Set(fadingMark{was, t, opacity})
		}
	}
	v.markIn = t.Add(markDelay)
	if end := v.fading.Peek().since.Add(markFade); end.After(v.markIn) {
		v.markIn = end
	}
}

// drawMark waits without animating, then eases into the repeating motion.
func (v *streamView) drawMark(m *markMotion) func(*ui.Painter, ui.Rect) {
	return func(p *ui.Painter, r ui.Rect) {
		age := p.Now().Sub(v.markIn)
		if age >= markFade {
			m.draw(p, r)
			return
		}
		if r.Intersect(p.Visible()).Empty() {
			return
		}
		if age < 0 {
			p.RepaintAfter(-age)
			return
		}
		p.AnimationFrame()
		q := m.at(p.Now())
		q.draw(p, r, markOpacity(age))
	}
}

// besideLine builds the mark of the line at, as a child of that line. It hangs in
// the room left of the reading column, so that the line stands where it does with
// no mark, and is there only while it moves or goes out.
func besideLine(v *streamView, at markAt, m *markMotion) {
	hung := func() ui.Element {
		return ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Left(-besideGap-toolIconSize), s.Top((toolRow-toolIconSize)/2), s.Width(toolIconSize), s.Height(toolIconSize))
	}
	ui.Show(func() bool { return v.moves(at) }, func() { hung().Draw(v.drawMark(m)) }, func() {
		ui.Show(func() bool { return at != markAt{} && v.fading.Get().at == at }, func() {
			hung().Draw(v.fading.Peek().drawOut(m))
		})
	})
}

// headerMark puts the opening mark after the timer and any chevron. A last
// line of the preceding Run can still be fading out.
func headerMark(v *streamView, row string) {
	ui.Show(func() bool { return v.moves(markAt{row: row}) }, func() {
		ui.Box().Style(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true), s.AlignSelf(s.Center)).Draw(v.drawMark(motionWorking))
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
		stopped.draw(p, r, f.opacity*ease(left, 0, 1))
	}
}
