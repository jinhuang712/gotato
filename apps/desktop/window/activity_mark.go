package window

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	markPeriod  = 1500 * time.Millisecond
	markFrame   = markPeriod / 18
	markGapCell = 1

	// The 5×5 grid has an 8-unit inset on a 640-unit drawing surface.
	markSize   = 640
	markCell   = 112
	markCorner = 28
	markInset  = 8
	markPitch  = 128
	arcPower   = 1.65
)

var markCells = [...]struct{ x, y float32 }{
	{4, 2}, {4, 1}, {3, 0}, {2, 0}, {1, 0}, {0, 1},
	{0, 2}, {0, 3}, {1, 4}, {2, 4}, {3, 4}, {4, 3},
}

// The animated grid belongs to the running conversation in the sidebar.
var (
	markBlue  = style.Hex("#00add8")
	twinTrack = style.LightDark(style.Hex("#c7c7c7"), style.Hex("#535353"))
	twinTrail = style.LightDark(style.Hex("#1b1b1b"), style.Hex("#fcfcfc"))
	twinHook  = style.LightDark(style.Hex("#535353"), style.Hex("#dadada"))
)

func twinStrength(phase float64, cell int) float32 {
	const halfLap = float64(len(markCells) / 2)
	angle := 2 * math.Pi * (phase - float64(cell)/halfLap)
	wave := (1 + math.Cos(angle)) / 2
	return float32(math.Pow(wave, arcPower))
}

func drawRunningMark(p *ui.Painter, r ui.Rect) {
	var phase float64
	if !p.ReduceMotion() {
		now := p.Now()
		phase = float64(now.Sub(now.Truncate(markPeriod))) / float64(markPeriod)
		// [LIVENESS] Every visible mark uses the same paint clock and frame boundaries.
		p.RepaintAfter(now.Truncate(markFrame).Add(markFrame).Sub(now))
	}

	unit := r.W / markSize
	cellSize := markCell * unit
	fill := func(x, y float32, ink style.Color) {
		p.Fill(ui.Rect{X: r.X + (markInset+markPitch*x)*unit, Y: r.Y + (markInset+markPitch*y)*unit, W: cellSize, H: cellSize}, ink, markCorner*unit)
	}
	const center = 2
	fill(center, center, markBlue)
	fill(center+1, center, twinHook)
	for i, cell := range markCells {
		if i == markGapCell {
			continue
		}
		fill(cell.x, cell.y, twinTrack)
		if alpha := twinStrength(phase, i); alpha > 0 {
			fill(cell.x, cell.y, twinTrail.Alpha(alpha))
		}
	}
}
