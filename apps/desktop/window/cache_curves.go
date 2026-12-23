package window

import (
	"fmt"
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The measures of the curves of the cache, in points.
const (
	// curveStroke is the width of a line, curvePad the room over and under
	// the highest and the lowest point, and curveEdge the room at its ends.
	curveStroke = 1.75
	curvePad    = 2
	curveEdge   = 1
	// curvePer is how many points a line has between two Turns, and curveSoft
	// how many neighbors on each side a point is averaged with.
	curvePer  = 12
	curveSoft = 7
)

// cacheInks are the colors of the three kinds of input, as the index of
// look.parts: read from the cache, written to it, and not cached.
var cacheInks = [3]int{2, 5, 1}

// of is the share of the input a Turn sent that is of the given kind.
func (c cacheShares) of(kind int) float64 {
	return [3]float64{c.Read, c.Write, c.Fresh}[kind]
}

// curveChart builds the three curves of the cache, drawn through the shares of
// the last Turns: no fill and no axes. It draws again only as the shares
// change. The smoothing makes a dip shallower than it was, so the pointer on a
// Turn's part of the chart says its true shares.
func (v *cardsView) curveChart(tall float32) ui.Element {
	a := v.a
	at := ui.NewSignal(-1)
	box := ui.Box().Label("Cache curves").Style(s.Width(s.Fill), s.Height(tall), s.NoShrink(true))
	box.Draw(v.paintCurves)
	ui.WatchFunc(a.usage.curve.Get, func(_, _ []cacheShares) { box.Repaint() }, slices.Equal)
	box.OnPointerMove(func(x, _ float32) { at.Set(turnAt(x, box.LayoutBounds().W, len(a.usage.curve.Peek()))) })
	box.OnHover(func(in bool) {
		if !in {
			at.Set(-1)
		}
	})
	return box.Tooltip(func() string { return curveTip(a.usage.curve.Get(), at.Get()) })
}

// paintCurves draws a line for each kind of input through its share in each
// Turn, a Turn alone as a level line.
func (v *cardsView) paintCurves(p *ui.Painter, r ui.Rect) {
	curve := v.a.usage.curve.Peek()
	if len(curve) == 0 {
		return
	}
	for kind, ink := range cacheInks {
		ys := make([]float32, len(curve))
		for i, shares := range curve {
			ys[i] = r.Y + curvePad + (r.H-2*curvePad)*(1-float32(shares.of(kind)))
		}
		p.StrokePath(curvePath(ys, r.X+curveEdge, r.W-2*curveEdge), curveStroke, v.a.look.parts[ink])
	}
}

// curvePath is the line through points whose heights are ys, spread over wide
// points from left. One point is two, so that it draws level.
func curvePath(ys []float32, left, wide float32) *ui.Path {
	if len(ys) == 1 {
		ys = []float32{ys[0], ys[0]}
	}
	step := wide / float32(len(ys)-1) / curvePer
	path := &ui.Path{}
	for k, y := range smoothed(ys) {
		if k == 0 {
			path.MoveTo(left, y)
			continue
		}
		path.LineTo(left+float32(k)*step, y)
	}
	return path
}

// turnAt is the Turn of n whose part of a chart wide points wide the pointer is
// in at x.
func turnAt(x, wide float32, n int) int {
	if n < 2 || wide <= 2*curveEdge {
		return n - 1
	}
	i := int(math.Round(float64((x - curveEdge) / ((wide - 2*curveEdge) / float32(n-1)))))
	return max(0, min(i, n-1))
}

// curveTip says the true shares of Turn at of the curve, and of the last one
// where the pointer is on none.
func curveTip(curve []cacheShares, at int) string {
	if len(curve) == 0 {
		return ""
	}
	if at < 0 {
		at = len(curve) - 1
	}
	c := curve[min(at, len(curve)-1)]
	return fmt.Sprintf("%s read, %s written, %s not cached", shareText(c.Read), shareText(c.Write), shareText(c.Fresh))
}

// tangents are the slopes of a smooth line through points a step apart that
// never goes past them: at a peak or a dip it is level.
func tangents(ys []float32) []float32 {
	n := len(ys)
	slope := func(i int) float32 { return ys[i+1] - ys[i] }
	out := make([]float32, n)
	for i := range out {
		switch {
		case i == 0:
			out[i] = slope(0)
		case i == n-1:
			out[i] = slope(n - 2)
		case slope(i-1)*slope(i) <= 0:
			out[i] = 0
		default:
			out[i] = 2 * slope(i-1) * slope(i) / (slope(i-1) + slope(i))
		}
	}
	return out
}

// smoothed is the heights of a line through the points ys, curvePer to a step,
// each averaged with its neighbors so that no corner is left.
func smoothed(ys []float32) []float32 {
	tangent := tangents(ys)
	last := (len(ys) - 1) * curvePer
	at := func(k int) float32 {
		k = max(0, min(k, last))
		i := min(k/curvePer, len(ys)-2)
		t := float32(k-i*curvePer) / curvePer
		t2, t3 := t*t, t*t*t
		return (2*t3-3*t2+1)*ys[i] + (t3-2*t2+t)*tangent[i] + (3*t2-2*t3)*ys[i+1] + (t3-t2)*tangent[i+1]
	}
	out := make([]float32, last+1)
	for k := range out {
		var sum, weights float32
		for d := -curveSoft; d <= curveSoft; d++ {
			w := float32(curveSoft + 1 - max(d, -d))
			sum, weights = sum+w*at(k+d), weights+w
		}
		out[k] = sum / weights
	}
	return out
}
