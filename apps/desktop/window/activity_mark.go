package window

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	brandSize   = 20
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

// The sidebar shows a single grid regardless of how many conversations run.
var (
	markBlue  = style.Hex("#00add8")
	twinTrack = style.LightDark(style.Hex("#c7c7c7"), style.Hex("#535353"))
	twinTrail = style.LightDark(style.Hex("#1b1b1b"), style.Hex("#fcfcfc"))
	markHook  = style.LightDark(style.Hex("#232323"), style.Hex("#fcfcfc"))
	twinHook  = style.LightDark(style.Hex("#535353"), style.Hex("#dadada"))
)

func twinStrength(phase float64, cell int) float32 {
	const halfLap = float64(len(markCells) / 2)
	angle := 2 * math.Pi * (phase - float64(cell)/halfLap)
	wave := (1 + math.Cos(angle)) / 2
	return float32(math.Pow(wave, arcPower))
}

// brand centers the mark over the action icons, below the title bar.
func (b *sidebar) brand() {
	const inset = rowPad + (iconSize-brandSize)/2
	ui.Row().Style(style.Height(controlHeight), style.Padding(0, inset), style.NoShrink(true)).Children(func() {
		ui.DynamicOn(b.a.anyRunning, func(running bool) {
			draw := drawIdleMark
			if running {
				draw = drawRunningMark
			}
			ui.Box().Label("Gotato").Style(style.Width(brandSize), style.Height(brandSize)).Draw(draw)
		})
	})
}

// markGrid draws the two center cells and returns the brush for the rim.
func markGrid(p *ui.Painter, r ui.Rect, hook style.Color) func(float32, float32, style.Color) {
	unit := r.W / markSize
	cellSize := markCell * unit
	fill := func(x, y float32, ink style.Color) {
		p.Fill(ui.Rect{X: r.X + (markInset+markPitch*x)*unit, Y: r.Y + (markInset+markPitch*y)*unit, W: cellSize, H: cellSize}, ink, markCorner*unit)
	}
	const center = 2
	fill(center, center, markBlue)
	fill(center+1, center, hook)
	return fill
}

// drawIdleMark uses the same contrasting hook as the still wordmark.
func drawIdleMark(p *ui.Painter, r ui.Rect) {
	fill := markGrid(p, r, markHook)
	for i, cell := range markCells {
		if i == markGapCell {
			continue
		}
		ink := twinHook
		if i == 0 || i == len(markCells)-1 {
			ink = markHook
		}
		fill(cell.x, cell.y, ink)
	}
}

func drawRunningMark(p *ui.Painter, r ui.Rect) {
	if p.ReduceMotion() {
		drawIdleMark(p, r)
		return
	}
	now := p.Now()
	phase := float64(now.Sub(now.Truncate(markPeriod))) / float64(markPeriod)
	p.RepaintAfter(now.Truncate(markFrame).Add(markFrame).Sub(now))

	fill := markGrid(p, r, twinHook)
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
