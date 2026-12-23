package window

import (
	"github.com/egoist/mygo/ui"

	s "github.com/egoist/mygo/style"
)

// The look of the cursor that the charts of one axis share, in points.
const (
	cursorDot  = 4.3
	cursorRing = 1.9
	cursorLine = 1
	cursorOn   = 3
	cursorOff  = 4
)

// paintCursorLine draws the cursor over the height of a chart.
func (k *kit) paintCursorLine(p *ui.Painter, r ui.Rect, x float32) {
	path := (&ui.Path{}).MoveTo(x, r.Y).LineTo(x, r.Y+r.H).Dash(0, cursorOn, cursorOff)
	p.StrokePath(path, cursorLine, k.look.muted)
}

// paintCursorDot marks the point of a curve the cursor is on, ringed in the
// ground so that it stands off the line.
func (k *kit) paintCursorDot(p *ui.Painter, x, y float32, ink s.Color) {
	paintDot(p, x, y, cursorDot+cursorRing/2, k.look.canvas)
	paintDot(p, x, y, cursorDot-cursorRing/2, ink)
}

// paintCursorSpan marks a stretch of a chart.
func (v *speedView) paintCursorSpan(p *ui.Painter, r ui.Rect, left, right float32) {
	p.Fill(ui.Rect{X: left, Y: r.Y, W: right - left, H: r.H}, v.a.look.fill2, cursorOn)
}

// trendPin is a place on the charts of one axis. A pinned one stays as the
// pointer moves on.
type trendPin[P comparable] struct {
	at     P
	pinned bool
}

// trendPointer is what the pointer or the arrow keys chose on the charts of one
// axis, its zero value while they chose nothing.
type trendPointer[P comparable] struct {
	now *ui.Signal[trendPin[P]]
	// holds reports whether the charts show a place.
	holds func(P) bool
}

func newTrendPointer[P comparable](holds func(P) bool) *trendPointer[P] {
	return &trendPointer[P]{ui.NewSignal(trendPin[P]{}), holds}
}

// at is the place chosen, and whether the charts show it.
func (c *trendPointer[P]) at() (P, bool) {
	at := c.now.Get().at
	return at, c.holds(at)
}

// peek is at, for what does not follow the cursor.
func (c *trendPointer[P]) peek() (at P, held bool) {
	ui.Untrack(func() struct{} {
		at, held = c.at()
		return struct{}{}
	})
	return at, held
}

// pinned reports whether the cursor stays on something the charts show.
func (c *trendPointer[P]) pinned() bool { return c.now.Get().pinned && c.holds(c.now.Get().at) }

// move moves a cursor that is not pinned.
func (c *trendPointer[P]) move(at P) {
	if !ui.Untrack(c.pinned) {
		c.now.Set(trendPin[P]{at: at})
	}
}

// leave takes a cursor that is not pinned off the charts.
func (c *trendPointer[P]) leave() {
	var none P
	c.move(none)
}

// press leaves the cursor where a click put it. A second click there lets it go.
func (c *trendPointer[P]) press(at P) {
	next := trendPin[P]{at, true}
	if c.now.Peek() == next {
		next.pinned = false
	}
	c.now.Set(next)
}

func (c *trendPointer[P]) pin(at P) { c.now.Set(trendPin[P]{at, true}) }

// release lets a pinned cursor go, and reports false when there is none.
func (c *trendPointer[P]) release() bool {
	if !ui.Untrack(c.pinned) {
		return false
	}
	c.now.Set(trendPin[P]{})
	return true
}
