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
func (a *App) paintCursorLine(p *ui.Painter, r ui.Rect, x float32) {
	path := (&ui.Path{}).MoveTo(x, r.Y).LineTo(x, r.Y+r.H).Dash(0, cursorOn, cursorOff)
	p.StrokePath(path, cursorLine, a.look.muted)
}

// paintCursorDot marks the point of a curve the cursor is on, ringed in the
// ground so that it stands off the line.
func (a *App) paintCursorDot(p *ui.Painter, x, y float32, ink s.Color) {
	paintDot(p, x, y, cursorDot+cursorRing/2, a.look.canvas)
	paintDot(p, x, y, cursorDot-cursorRing/2, ink)
}

// paintCursorSpan marks a stretch of a chart.
func (a *App) paintCursorSpan(p *ui.Painter, r ui.Rect, left, right float32) {
	p.Fill(ui.Rect{X: left, Y: r.Y, W: right - left, H: r.H}, a.look.fill2, cursorOn)
}
