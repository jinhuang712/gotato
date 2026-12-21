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
	workMark    = 16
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

type activityMark struct {
	track, nearGap, trail style.Color
	first, second         style.Color
	strength              func(phase float64, cell int) float32
	openGap               bool
}

var (
	markBlue   = style.Hex("#00add8")
	twinTrack  = style.LightDark(style.Hex("#c7c7c7"), style.Hex("#535353"))
	streamMark = activityMark{
		track:    style.LightDark(style.Hex("#939393"), style.Hex("#898989")),
		nearGap:  style.LightDark(style.Hex("#767676"), style.Hex("#979797")),
		trail:    markBlue,
		first:    style.LightDark(style.Hex("#232323"), style.Hex("#fcfcfc")),
		second:   style.LightDark(style.Hex("#232323"), style.Hex("#fcfcfc")),
		strength: streamStrength,
	}
	twinMark = activityMark{
		track:    twinTrack,
		nearGap:  twinTrack,
		trail:    style.LightDark(style.Hex("#1b1b1b"), style.Hex("#fcfcfc")),
		first:    markBlue,
		second:   style.LightDark(style.Hex("#535353"), style.Hex("#dadada")),
		strength: twinStrength,
		openGap:  true,
	}
)

// markWave maps the crest to full ink and the trough to the bare track.
func markWave(angle float64) float64 { return (1 + math.Cos(angle)) / 2 }

func streamStrength(phase float64, cell int) float32 {
	// Wrap the signed distance from the crest to [-2, 10).
	const rim = float64(len(markCells))
	distance := math.Mod(rim*phase-float64(cell)+rim+2, rim) - 2
	if distance >= 2 {
		return 0
	}
	return float32(markWave(math.Pi * distance / 2))
}

func twinStrength(phase float64, cell int) float32 {
	const halfLap = float64(len(markCells) / 2)
	wave := markWave(2 * math.Pi * (phase - float64(cell)/halfLap))
	return float32(math.Pow(wave, arcPower))
}

func (mark activityMark) element(size float32) ui.Element {
	return ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true)).Draw(mark.draw)
}

func (mark activityMark) draw(p *ui.Painter, r ui.Rect) {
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
	fill(center, center, mark.first)
	fill(center+1, center, mark.second)
	for i, cell := range markCells {
		if i == markGapCell && mark.openGap {
			continue
		}
		if i != markGapCell {
			fill(cell.x, cell.y, mark.background(i))
		}
		if alpha := mark.strength(phase, i); alpha > 0 {
			fill(cell.x, cell.y, mark.trail.Alpha(alpha))
		}
	}
}

func (mark activityMark) background(i int) style.Color {
	if i == 0 || i == len(markCells)-1 {
		return mark.nearGap
	}
	return mark.track
}
