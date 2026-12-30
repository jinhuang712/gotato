package window

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// The reach of the grip, in window points: how far from the frame an edge is
// felt, how long a corner is, how far from the pointer the squares stand along
// an edge, and how near to the end of the edge they may come.
const (
	gripRim    = 6
	gripCorner = 16
	gripAside  = 19
	gripEnd    = 18
)

// The look of the grip, in window points: the room between two squares and
// from the frame along an edge and in a corner, the side of a square, and
// how much the squares part and grow while held.
const (
	gripGap         = 4.25
	gripInset       = 4.6
	gripCornerGap   = 3.35
	gripCornerInset = 8.3
	gripSide        = 2.45
	gripSpread      = 0.52
	gripGrow        = 0.10
)

// The ink of the squares at rest, and what a press adds to the outer two and
// to the middle one.
const (
	gripInk        = 0.5
	gripPressOuter = 0.15
	gripPressInner = 0.48
)

// How long the pointer rests on an edge before the grip shows, and how long it
// takes to come, to go when the pointer leaves, and to go after a release.
const (
	gripRest    = 170 * time.Millisecond
	gripCome    = 165 * time.Millisecond
	gripGo      = 140 * time.Millisecond
	gripRelease = 190 * time.Millisecond
)

// resizeEdge names a side (-1 for left or top, +1 for right or bottom)
// or a corner. pin is the position along a straight edge, in window points.
type resizeEdge struct {
	x, y float64
	pin  float64
}

// resizeAt is the edge or corner under a point of a window of w by h, or
// nothing when the point is on neither.
func resizeAt(x, y, w, h float64) resizeEdge {
	const rim, corner = gripRim, gripCorner
	if x < -rim || x > w+rim || y < -rim || y > h+rim {
		return resizeEdge{}
	}
	// Inside the rim, only the lower corners have room for an extra
	// hover target. The upper ones belong to the title bar controls.
	if x > rim && x < w-rim && y > rim && y < h-rim && (y <= h-corner || x >= corner && x <= w-corner) {
		return resizeEdge{}
	}
	axis := func(v, size float64) float64 {
		if v < corner {
			return -1
		}
		if v > size-corner {
			return 1
		}
		return 0
	}
	edge := resizeEdge{x: axis(x, w), y: axis(y, h)}
	switch {
	case edge.x == 0:
		edge.pin = x
	case edge.y == 0:
		edge.pin = y
	}
	return edge
}

// resizeGrip draws three squares at the edge the pointer rests on, and holds
// them there while the person resizes the window. near is the edge under the
// pointer, at the one drawn, and offset the side of the pointer it stands on.
type resizeGrip struct {
	ctx          *ui.Context
	box          ui.Element
	near, at     resizeEdge
	offset       float64
	dragging     bool
	cancel       func()
	shown, press *ui.Animated
}

func gripMotion(d time.Duration) ui.Animation {
	return ui.Animation{Duration: d, Ease: ui.EaseInOut}
}

func (g *resizeGrip) view() {
	g.ctx = ui.Current()
	motion := gripMotion(gripCome)
	g.shown = ui.NewAnimated(0, motion)
	g.press = ui.NewAnimated(0, motion)
	g.box = ui.Box().Style(filling).IgnoreInput(true).Draw(g.draw)
	ui.Effect(func() {
		g.shown.Get()
		g.press.Get()
		g.ctx.Zoom()
		g.box.Repaint()
	})
}

func (g *resizeGrip) cancelHover() {
	if g.cancel != nil {
		g.cancel()
		g.cancel = nil
	}
}

// aim chooses which side of the cursor to use on entering an edge. Keep
// that side through the middle of the window and into the drag.
func (g *resizeGrip) aim(edge resizeEdge) bool {
	same := edge.x == g.near.x && edge.y == g.near.y
	if !same && (edge.x == 0) != (edge.y == 0) {
		bounds := g.box.LayoutBounds()
		length := bounds.W
		if edge.x != 0 {
			length = bounds.H
		}
		g.offset = gripAside
		if edge.pin >= float64(length*g.ctx.Zoom())/2 {
			g.offset = -gripAside
		}
	}
	if edge.pin != 0 {
		edge.pin += g.offset
	}
	g.near = edge
	return same
}

func (g *resizeGrip) hover(edge resizeEdge) {
	if g.dragging {
		return
	}
	same := g.aim(edge)
	if same {
		if g.cancel == nil && g.near != (resizeEdge{}) {
			g.at = g.near
			g.box.Repaint()
		}
		return
	}
	g.cancelHover()
	g.shown.Animate(0, gripMotion(gripGo))
	if edge != (resizeEdge{}) {
		g.cancel = g.ctx.After(gripRest, func() {
			g.cancel = nil
			g.at = g.near
			g.shown.Animate(1, gripMotion(gripCome))
		})
	}
}

func (g *resizeGrip) start(edge resizeEdge) {
	g.cancelHover()
	g.aim(edge)
	g.at = g.near
	g.dragging = true
	g.shown.Set(1)
	g.press.Set(1)
}

func (g *resizeGrip) end() {
	g.dragging = false
	g.near = resizeEdge{}
	g.cancelHover()
	release := gripMotion(gripRelease)
	g.shown.Animate(0, release)
	g.press.Animate(0, release)
}

func (g *resizeGrip) draw(p *ui.Painter, r ui.Rect) {
	if g.shown.Peek() == 0 {
		return
	}
	zoom := float64(g.ctx.Zoom())
	w, h := float64(r.W)*zoom, float64(r.H)*zoom
	press := float64(g.press.Peek())
	spread := press
	if p.ReduceMotion() {
		spread = 0
	}
	gap, inset := gripGap, gripInset
	edge := g.at
	corner := edge.x != 0 && edge.y != 0
	if corner {
		gap, inset = gripCornerGap, gripCornerInset
	}
	center := func(dir, length float64) float64 {
		if dir < 0 {
			return inset
		}
		if dir > 0 {
			return length - inset
		}
		return min(max(edge.pin, gripEnd), length-gripEnd)
	}
	x, y := center(edge.x, w), center(edge.y, h)
	dx, dy := 1., 0.
	if corner {
		dx, dy = edge.x, -edge.y
	} else if edge.x != 0 {
		dx, dy = 0, 1
	}
	var q squares
	for i := range 3 {
		step := float64(i-1) * (gap + gripSpread*spread)
		q[i] = square{(x + dx*step) / zoom, (y + dy*step) / zoom, (gripSide + gripGrow*spread) / zoom, gripInk + gripPressOuter*press, 0}
	}
	q[1].ink = gripInk + gripPressInner*press
	q[1].blue = press
	q.draw(p, r, float64(g.shown.Peek()))
}
