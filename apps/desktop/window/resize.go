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
// them there while the person drags it. near is the edge under the pointer, at the
// one drawn, and offset the side of the pointer it stands on. inset is how far from
// the edge the squares stand, in points, and 0 for the edges of the window.
type resizeGrip struct {
	inset        float32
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

// show has the grip stand at an edge that no pointer rests on, for the keyboard.
func (g *resizeGrip) show(edge resizeEdge) {
	g.cancelHover()
	g.near, g.at = edge, edge
	g.box.Repaint()
	g.shown.Animate(1, gripMotion(gripCome))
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
	spread := spreadOf(p, press)
	gap, inset := gripGap, gripInset
	edge := g.at
	corner := edge.x != 0 && edge.y != 0
	switch {
	case corner:
		gap, inset = gripCornerGap, gripCornerInset
	case g.inset > 0:
		inset = float64(g.inset) * zoom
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
	step := (gap + gripSpread*spread) / zoom
	middle := square{x: x / zoom, y: y / zoom, side: (gripSide + gripGrow*spread) / zoom}
	q := gripSquares(middle, dx*step, dy*step, press)
	drawSquares(p, r, q, float64(g.shown.Peek()))
}

// gripSquares are the three squares of a grip around its middle one, each a step of
// dx and dy from the one before. As it is held they grow stronger, and the middle one
// turns blue.
func gripSquares(middle square, dx, dy, press float64) []square {
	middle.ink = gripInk + gripPressOuter*press
	before, after := middle, middle
	before.x, before.y = middle.x-dx, middle.y-dy
	after.x, after.y = middle.x+dx, middle.y+dy
	middle.ink, middle.blue = gripInk+gripPressInner*press, press
	return []square{before, middle, after}
}

// spreadOf is how far the squares of a grip part when it is held as far as press
// says: not at all with less motion, where only their ink changes.
func spreadOf(p *ui.Painter, press float64) float64 {
	if p.ReduceMotion() {
		return 0
	}
	return press
}
