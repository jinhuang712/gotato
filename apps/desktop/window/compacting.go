package window

import (
	"math"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// compactingID names the item that stands for a compaction in flight, where the
// one it ends as will stand.
const compactingID = "compacting"

// withCompacting is items with a compaction in flight at their end. A compaction
// between two Runs shows only while the conversation is followed, since no Event
// can end it otherwise.
func (cv *conversation) withCompacting(items []*timeline.Item, run timeline.Run) []*timeline.Item {
	if !cv.state().Compacting() || cv.elsewhere() || !run.Running && cv.unread.Get() != "" {
		return items
	}
	return append(slices.Clip(items), &timeline.Item{ID: compactingID, Kind: timeline.ItemCompaction, At: lastAt(items)})
}

// timeCompacting keeps when a compaction begins, so that its mark moves once. One
// that is under way as the conversation shows began before.
func (v *streamView) timeCompacting() {
	c, shown := ui.Current(), false
	ui.Watch(func() bool { return v.cv.state().Compacting() }, func(on, _ bool) {
		if on && shown {
			v.compactingFrom = c.Now()
		}
		shown = true
	})
}

// The sizes of the line of a compaction, in points: its height, which is the same
// in flight and after, and in flight the slot of its mark and the room beside it.
const (
	compactionTall = 15
	pressSlot      = 16
	pressGap       = 7
)

// compactingLine builds the rule of a compaction in flight.
func (v *streamView) compactingLine() {
	ruleAround(func() {
		ui.Row().Style(s.Gap(pressGap), s.NoShrink(true)).Children(func() {
			ui.Box().Style(s.Width(pressSlot), s.Height(pressSlot), s.NoShrink(true)).Draw(v.drawPress)
			ui.Text("Compacting context").Style(s.FontSize(sizeUI), s.TextColor(colors.text2), s.SingleLine(true))
		})
	}).Style(s.Height(compactionTall))
}

// The motion of the mark, as parts of pressTime: the first pair presses together
// from pressFirst on, each next one pressBeat later, for pressLong. By pressDone
// all four rest.
const (
	pressTime  = 3 * time.Second
	pressPairs = 4
	pressFirst = 0.12
	pressBeat  = 0.10
	pressLong  = 0.36
	pressDone  = pressFirst + (pressPairs-1)*pressBeat + pressLong
)

// The squares of the mark, in points of its slot: how far the middle of a pair is
// from that of the slot, how far a small square starts from the middle of its
// pair, and the sides of a small square and of the one that a pair becomes.
const (
	pressApart  = 3.97
	pressSpread = 2
	pressSmall  = 2.8
	pressFull   = 5.5
)

// The ink of a pair that is one, and how much of the blue the last pair takes,
// which starts pressWarm into its press.
const (
	pressInk  = 0.68
	pressBlue = 0.85
	pressWarm = 0.15
)

// drawPress paints the mark of the compaction in flight, and asks for frames only
// until it rests.
func (v *streamView) drawPress(p *ui.Painter, r ui.Rect) {
	if r.Intersect(p.Visible()).Empty() {
		return
	}
	age := p.Now().Sub(v.compactingFrom)
	at := min(float64(age)/float64(pressTime), pressDone)
	if at >= pressDone || p.ReduceMotion() {
		drawSquares(p, r, pressSquares(pressDone), 1)
		return
	}
	nextFrame(p, glideFrame)
	drawSquares(p, r, pressSquares(at), markOpacity(age))
}

// pressSquares are the eight small squares of the mark at t of pressTime. They
// press together in pairs, in reading order, into four, and the last one turns
// blue.
func pressSquares(t float64) []square {
	// The two of a pair, one over the other, are as strong as one square of pressInk.
	half := 1 - math.Sqrt(1-pressInk)
	const middle = pressSlot / 2
	q := make([]square, 0, 2*pressPairs)
	for i := range pressPairs {
		start := pressFirst + pressBeat*float64(i)
		u := ease(t, start, start+pressLong)
		pair := square{x: middle - pressApart, y: middle - pressApart, side: lerp(pressSmall, pressFull, u), ink: half}
		if i%2 == 1 {
			pair.x = middle + pressApart
		}
		if i >= pressPairs/2 {
			pair.y = middle + pressApart
		}
		if i == pressPairs-1 {
			pair.blue = pressBlue * ease(u, pressWarm, 1)
		}
		left, right := pair, pair
		left.x -= pressSpread * (1 - u)
		right.x += pressSpread * (1 - u)
		q = append(q, left, right)
	}
	return q
}
