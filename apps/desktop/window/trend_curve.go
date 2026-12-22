package window

import (
	"math"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	s "github.com/egoist/mygo/style"
)

// The look of a trend: the width of its line, of a line in a narrow chart, how
// strong its fade starts, and the radius of a point that stands alone.
const (
	trendStroke     = 2.25
	trendStrokeThin = 1.8
	trendFade       = 0.17
	trendAlone      = 2.7
	// trendDown is the angle of a fade from the top to the foot, in degrees.
	trendDown = 180
	// trendSlit is the widest a slit between two points gets, and
	// trendSlitShare the share of the room between them it takes at most.
	trendSlit      = 5
	trendSlitShare = 0.23
)

// trendFill is how strong the fill under a line is at its top and at its foot.
type trendFill struct{ top, foot float32 }

// softFill is the fade to nothing under a line that stands alone.
var softFill = trendFill{top: trendFade}

// trendCurve is a soft line through the points at xs and ys, fractions of its
// chart, over a fill down to the line through floor, or to the foot of the chart
// without one. A NaN height breaks the line, and a narrow slit parts it before
// each point of slits. dash and apart are the lengths of a dash of the line and of
// the room after it, 0 for a whole line. It keeps its paths until the chart
// changes its box.
type trendCurve struct {
	xs, ys, floor []float32
	slits         []int
	fill          trendFill
	dash, apart   float32

	box        ui.Rect
	line, area *ui.Path
	kept       *ui.Path
}

// paint draws the curve in the box r of its chart, in the color ink with a line of
// the given width.
func (c *trendCurve) paint(p *ui.Painter, r ui.Rect, ink s.Color, width float32) {
	if c.line == nil || c.box != r {
		c.shape(r)
	}
	draw := func() {
		if c.area != nil {
			p.FillPathGradient(c.area, ui.LinearGradient{From: ink.Alpha(c.fill.top), To: ink.Alpha(c.fill.foot), Angle: trendDown})
		}
		p.StrokePath(c.line, width, ink)
	}
	if c.kept == nil {
		draw()
	} else {
		p.ClipPath(c.kept, draw)
	}
	for i := range c.ys {
		if c.alone(i) {
			paintDot(p, chart.X(r, c.xs[i]), chart.Y(r, c.ys[i]), trendAlone, ink)
		}
	}
}

func (c *trendCurve) shape(r ui.Rect) {
	c.box = r
	c.line = chart.Line(r, c.xs, c.ys, chart.CurveMonotone).Dash(0, c.dash, c.apart)
	if c.fill != (trendFill{}) {
		c.area = chart.Area(r, c.xs, c.floor, c.ys, chart.CurveMonotone)
	}
	c.kept = c.between(r)
}

// between is the bands of the chart that the slits leave, nil without slits.
func (c *trendCurve) between(r ui.Rect) *ui.Path {
	if len(c.slits) == 0 {
		return nil
	}
	path := &ui.Path{}
	left := r.X - trendStroke
	band := func(right float32) {
		top, foot := r.Y-trendStroke, r.Y+r.H
		path.MoveTo(left, top).LineTo(right, top).LineTo(right, foot).LineTo(left, foot).Close()
	}
	for _, i := range c.slits {
		before, after := chart.X(r, c.xs[i-1]), chart.X(r, c.xs[i])
		half := min(trendSlit, (after-before)*trendSlitShare) / 2
		band((before+after)/2 - half)
		left = (before+after)/2 + half
	}
	band(r.X + r.W + trendStroke)
	return path
}

// alone reports whether point i has no point beside it to draw a line to.
func (c *trendCurve) alone(i int) bool {
	known := func(i int) bool { return i >= 0 && i < len(c.ys) && !math.IsNaN(float64(c.ys[i])) }
	return known(i) && !known(i-1) && !known(i+1)
}

func paintDot(p *ui.Painter, x, y, radius float32, ink s.Color) {
	p.Fill(ui.Rect{X: x - radius, Y: y - radius, W: 2 * radius, H: 2 * radius}, ink, radius)
}
