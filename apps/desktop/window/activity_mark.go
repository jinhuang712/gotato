package window

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// brandDrop pads the bottom of the brand row, so that the brand stands
	// nearer the title bar than the actions.
	brandDrop = 8
	// brandLift moves the mark up without moving the actions below it.
	brandLift = 6
	// The wordmark's box has the 7:2 shape of its view box, in whole points,
	// so that rounding to pixels never scales the letters.
	wordmarkWidth  = 70
	wordmarkHeight = 20

	markPeriod  = 1500 * time.Millisecond
	markFrame   = markPeriod / 18
	markGapCell = 1

	markColumns     = 5
	markCornerRatio = 0.25
	arcPower        = 1.65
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

// wordmark uses the lettering and the blue period from scripts/desktop-icon.py.
// Its view box aligns the first letter with the action labels underneath.
var wordmark = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="107.75 13 262.5 75">
<g transform="translate(115 48)" fill="none" stroke="currentColor" stroke-width="9.5" stroke-linecap="round" stroke-linejoin="round">
<circle cx="16" cy="0" r="16"/><path d="M32-16V16C32 33 18 39 3 31"/>
<circle cx="64" cy="0" r="16"/>
<path d="M98-28V5Q98 18 110 15M90-15H109"/>
<circle cx="137" cy="0" r="16"/><path d="M153-16V16"/>
<path d="M173-28V5Q173 18 185 15M165-15H184"/>
<circle cx="211" cy="0" r="16"/></g>
<circle cx="359" cy="61.75" r="7" fill="#00add8"/></svg>`))

func twinStrength(phase float64, cell int) float32 {
	const halfLap = float64(len(markCells) / 2)
	angle := 2 * math.Pi * (phase - float64(cell)/halfLap)
	wave := (1 + math.Cos(angle)) / 2
	return float32(math.Pow(wave, arcPower))
}

// brand aligns the G and wordmark with the action icons and their labels.
// The G spans the height of the t, from its cap to the foot of the o's.
func (b *sidebar) brand() {
	// In a centered row each one-sided margin moves the image half as far.
	const gridLift = 2 // points
	// Lay out the mark at its new position to avoid blurring it at fractional
	// zoom. Let presses through to the title bar where the two overlap.
	ui.Row().IgnoreInput(true).Style(style.Height(controlHeight), style.Margin(-brandLift, 0, brandLift, 0),
		style.Padding(0, rowPad, brandDrop, rowPad), style.Gap(gapLoose), style.NoShrink(true)).Children(func() {
		ui.DynamicOn(b.a.anyRunning, func(running bool) {
			draw := drawIdleMark
			if running {
				draw = drawRunningMark
			}
			ui.Box().Label("Gotato").Style(style.Width(iconSize), style.Height(iconSize), style.Margin(0, 0, 2*gridLift, 0), style.NoShrink(true)).Draw(draw)
		})
		// An Icon would paint the period in the color of the letters.
		ui.Image(wordmark).Style(style.Width(wordmarkWidth), style.Height(wordmarkHeight), style.NoShrink(true), style.TextColor(colors.text))
	})
}

// markGrid draws the two center cells and returns the brush for the rim.
func markGrid(p *ui.Painter, r ui.Rect, hook style.Color) func(float32, float32, style.Color) {
	// A fractional gap rounds away between the 3 pt cells on a Retina screen.
	// Leave one physical pixel between them at both 1× and 2×.
	pitch := r.W / markColumns
	cellSize := pitch - 1/p.Scale()
	fill := func(x, y float32, ink style.Color) {
		p.Fill(ui.Rect{X: r.X + pitch*x, Y: r.Y + pitch*y, W: cellSize, H: cellSize}, ink, cellSize*markCornerRatio)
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
