package window

import (
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	s "github.com/egoist/mygo/style"
)

// The sizes of a chart of an expanded view, in points.
const (
	// trendNarrow is the width under which a chart has a thinner line and less
	// room beside it.
	trendNarrow    = 540
	trendTop       = 9
	trendEdge      = 9
	trendLabelGap  = 10
	trendLabelSize = 11
	// trendFoot is the room under a curve, and trendAxisFoot the room that also
	// holds the shared axis.
	trendFoot     = 8
	trendAxisFoot = 26
	trendPlotOver = 10
)

// The least room between two numbers of replies on an axis, in points, in a
// wide and in a narrow chart. endRoom is what a number keeps from the first and
// the last one.
const (
	replyRoom = 80
	replyThin = 57
	endRoom   = 42
)

// trendRoom is the room around the curve of a chart: for the values of the
// vertical axis, in a wide and in a narrow chart, and under it.
type trendRoom struct{ left, leftThin, foot float32 }

// area is the part of a chart's box that the curve takes.
func (m trendRoom) area(r ui.Rect) ui.Rect {
	left := m.left
	if r.W < trendNarrow {
		left = m.leftThin
	}
	return ui.Rect{X: r.X + left, Y: r.Y + trendTop, W: max(r.W-left-trendEdge, 1), H: r.H - trendTop - m.foot}
}

// trendWidth is the width of the line of a curve in a chart wide points wide.
func trendWidth(wide float32) float32 {
	if wide < trendNarrow {
		return trendStrokeThin
	}
	return trendStroke
}

// trendCharts builds the charts of one axis as one element, which the arrow
// keys step through and assistive technology reads as spoken says. left runs as
// the pointer leaves them.
func trendCharts(name string, spoken func() string, step func(by int), left, build func()) {
	ui.Shortcut(0, ui.KeyLeft, func() { step(-1) })
	ui.Shortcut(0, ui.KeyRight, func() { step(1) })
	ui.Column().Key(name).Label(name).Value(spoken).Focusable().FocusRing(false).Style(s.Grow(1), s.NoShrink(true), s.Gap(trendPlotOver)).
		OnHover(func(in bool) {
			if !in {
				left()
			}
		}).
		Children(build)
}

// trendChart is one chart: its height, what it draws in the area of its curve
// and in its whole box, and what the pointer does at a fraction of the axis.
type trendChart struct {
	name        string
	least, most float32
	room        trendRoom
	// reads and follows read what the drawing and the cursor over it are made
	// from.
	reads, follows func()
	paint          func(p *ui.Painter, r, box ui.Rect)
	cursor         func(p *ui.Painter, r ui.Rect)
	move, press    func(f float32)
}

// build builds the chart, and the cursor over it as an element of its own, so
// that the pointer repaints no curve.
func (c trendChart) build() {
	drawing := ui.Box().Label(c.name).Style(s.Grow(c.most), s.NoShrink(true), s.MinHeight(c.least), s.MaxHeight(c.most), s.Cursor(s.CursorCrosshair))
	drawing.Draw(func(p *ui.Painter, box ui.Rect) { c.paint(p, c.room.area(box), box) })
	ui.Effect(func() {
		c.reads()
		drawing.Repaint()
	})
	at := func(x float32) float32 {
		r := c.room.area(ui.Rect{W: drawing.LayoutBounds().W})
		return (x - r.X) / r.W
	}
	drawing.OnPointerMove(func(x, _ float32) { c.move(at(x)) })
	drawing.OnPointer(func(e ui.PointerEvent) {
		if e.Kind == ui.PointerPress && e.Button == 0 {
			c.press(at(e.X))
		}
	})
	drawing.Children(func() {
		over := ui.Box().PassThrough(true).Style(s.Width(s.Fill), s.Height(s.Fill))
		over.Draw(func(p *ui.Painter, box ui.Rect) { c.cursor(p, c.room.area(box)) })
		ui.Effect(func() {
			c.follows()
			over.Repaint()
		})
	})
}

// tickText shapes one value of an axis.
func tickText(p *ui.Painter, label string) *ui.TextLayout {
	return p.ShapeText(label, s.Of(s.FontSize(trendLabelSize), s.FontFeatures("tnum")), 0)
}

// paintTick writes one value of an axis, centered on y, and at x as align says.
func (k *kit) paintTick(p *ui.Painter, text *ui.TextLayout, x, y float32, align s.Alignment) {
	switch align {
	case s.End:
		x -= text.Width
	case s.Center:
		x -= text.Width / 2
	}
	p.Text(text, x, y-text.Height/2, k.look.text2)
}

// paintValues writes the values of the vertical axis beside the area r.
func (k *kit) paintValues(p *ui.Painter, r ui.Rect, ticks []chart.Tick) {
	for _, t := range ticks {
		k.paintTick(p, tickText(p, t.Label), r.X-trendLabelGap, chart.Y(r, t.At), s.End)
	}
}

// paintAxis writes the ticks of the shared axis at the foot of the box around
// the area r.
func (k *kit) paintAxis(p *ui.Painter, r, box ui.Rect, ticks []chart.Tick) {
	y := box.Y + box.H - trendLabelSize/2
	for _, t := range ticks {
		text := tickText(p, t.Label)
		x, align := axisSpot(chart.X(r, t.At), text.Width, box.X+box.W)
		k.paintTick(p, text, x, y, align)
	}
}

// axisSpot is where a label as wide as wide stands for a tick at x: centered
// under it, or against the edge it would reach past.
func axisSpot(x, wide, edge float32) (at float32, align s.Alignment) {
	if x+wide/2 > edge {
		return edge, s.End
	}
	return x, s.Center
}

// tickRoom is the least room between two labels of the shared axis in a chart of
// the given width.
func tickRoom(width float32) float32 {
	if width < trendNarrow {
		return replyThin
	}
	return replyRoom
}

// evenly spaces n points over the axis.
func evenly(n int) []float32 {
	scale := chart.NewLinear(0, float64(n-1))
	xs := make([]float32, n)
	for i := range xs {
		xs[i] = scale.At(float64(i))
	}
	return xs
}

// replyTicks number the first and the last of the replies at xs in a chart of
// the given width, and round numbers between.
func replyTicks(xs []float32, number func(i int) int, width float32) []chart.Tick {
	n := len(xs)
	every := replySpacing(width/float32(max(n-1, 1)), tickRoom(width))
	var out []chart.Tick
	for i, at := range xs {
		x := at * width
		inner := number(i)%every == 0 && x > endRoom && width-x > endRoom
		if i == 0 || i == n-1 || inner {
			out = append(out, chart.Tick{At: at, Label: strconv.Itoa(number(i))})
		}
	}
	return out
}

// replySpacing is the least of 1, 2, 5, 10, 20, 50 and so on that sets numbers
// room apart, with step points between two replies.
func replySpacing(step, room float32) int {
	for tens := 1; ; tens *= 10 {
		for _, round := range []int{1, 2, 5} {
			if step*float32(round*tens) >= room {
				return round * tens
			}
		}
	}
}
