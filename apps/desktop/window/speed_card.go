package window

import (
	"fmt"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	speedTitle      = "Speed"
	speedLatest     = "Latest"
	speedAverage    = "Average"
	speedFirst      = "First token"
	speedPeak       = "Peak"
	speedAvgFirst   = "Avg TTFT"
	speedOutput     = "Output"
	speedMediumRows = 3
	speedDetailRows = 5
	speedWideRows   = 3
)

func (a *App) speedCard(card CardPref) cardFace {
	return cardFace{
		label: "Speed card",
		body:  func() { a.speedFace(card) },
		details: func(open *ui.Signal[bool]) {
			ui.Column().Style(s.Padding(menuPad/2, menuPad, menuPad, menuPad)).Children(func() { a.speedWhole(gridOf(0)) })
			a.contextLink(open)
		},
	}
}

func (a *App) speedFace(card CardPref) {
	switch {
	case card.Size == cardMedium:
		a.speedHead()
		a.speedTable(mediumGrid, filesOver, speedLatest, speedAverage, speedFirst)
	case card.Size == cardLarge:
		a.speedWhole(a.placeGrid(cardSpeed))
	case card.Place == placeComposer:
		a.oneLine(speedTitle, func() {
			a.figuresOf(a.speedRate, a.look.text)
			a.speedClock("", endsIcon)
		})
	default:
		ui.DynamicOn(a.speedReadout, func(r speedReading) {
			if r.Latest > 0 {
				a.cardFigure(speedTitle, smallSpeedNumber(r), "tok/s", a.look.text)
			}
		})
		ui.Row().Style(s.Height(cardHead), s.NoShrink(true)).Children(func() { a.speedClock("TTFT ", endsSmall) })
	}
}

func smallSpeedNumber(r speedReading) string {
	if r.Latest >= 10*thousand {
		prefix := ""
		if r.Live {
			prefix = "~"
		}
		return prefix + thousands(int(r.Latest))
	}
	return speedNumber(r)
}

func (a *App) speedReadout() speedReading {
	if sum := a.usage.speed.Get(); sum != nil {
		return sum.speedReading
	}
	return speedReading{}
}

func (a *App) speedRate() string {
	return speedText(a.speedReadout())
}

func (a *App) speedClock(prefix string, size float32) {
	text := ui.NewMemo(func() string { return firstToken(a.speedReadout().FirstToken) })
	ui.Show(func() bool { return text.Get() != "" }, func() {
		ui.Row().Style(s.Gap(endsGap), s.NoShrink(true)).Children(func() {
			a.mark(clockIcon, a.look.text2, size)
			a.figuresOf(func() string { return prefix + text.Get() }, a.look.text2)
		})
	})
}

func (a *App) speedHead() {
	a.headLine(speedTitle, func() {
		a.speedClock("TTFT ", endsIcon)
		a.figuresOf(a.speedRate, a.look.text).Style(stressed)
	})
}

// speedWhole puts the curve above the figures in the sidebar, and to their
// left when the card has room for three columns.
func (a *App) speedWhole(first grid) {
	a.speedHead()
	a.wideBox(first, func(g grid) {
		if g.columns == 1 {
			a.speedChart(curveTall).Style(s.Margin(curveOver, 0, 0, 0))
			a.speedTable(g, curveOver, speedLatest, speedAverage, speedPeak, speedAvgFirst, speedOutput)
			return
		}
		a.speedWide(g.column())
	})
}

func (a *App) speedWide(g grid) {
	column := s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0))
	ui.Row().Style(s.Margin(curveSide, 0, 0, 0), s.Gap(fileApart), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		a.speedChart(speedWideRows*g.tall - curveSide).Style(column)
		ui.Column().Style(column, s.AlignSelf(s.Start)).Children(func() { a.speedTable(g, 0, speedLatest, speedAverage) })
		ui.Column().Style(column).Children(func() { a.speedTable(g, 0, speedPeak, speedAvgFirst, speedOutput) })
	})
}

func (a *App) speedTable(g grid, over float32, names ...string) {
	values := ui.NewMemo(func() [speedDetailRows]string {
		sum := a.usage.speed.Get()
		var out [speedDetailRows]string
		for i, name := range names {
			out[i] = speedValue(sum, name)
		}
		return out
	})
	ui.DynamicOn(values.Get, func(values [speedDetailRows]string) {
		// A measure that is not known is not a row.
		var lines []tableRow
		for i, name := range names {
			if values[i] != "" {
				lines = append(lines, tableRow{name: name, value: values[i]})
			}
		}
		a.table(g.look(lines), over, lines)
	})
}

func speedValue(sum *speedSummary, name string) string {
	if sum == nil {
		return ""
	}
	switch name {
	case speedLatest:
		return speedText(sum.speedReading)
	case speedAverage:
		return knownSpeed(sum.Average)
	case speedFirst:
		return firstToken(sum.FirstToken)
	case speedPeak:
		return knownSpeed(sum.Peak)
	case speedAvgFirst:
		return firstToken(sum.AvgFirstToken)
	case speedOutput:
		return strconv.FormatUint(sum.TotalOutput, 10)
	}
	return ""
}

func knownSpeed(rate float64) string {
	if rate <= 0 {
		return ""
	}
	return speedText(speedReading{Latest: rate})
}

func speedBody(c CardPref, wide float32) float32 {
	if c.Size == cardMedium {
		return mediumGrid.height(speedMediumRows, filesOver)
	}
	g := gridOf(inside(wide))
	if g.columns > 1 {
		return curveSide + speedWideRows*g.tall
	}
	return curveOver + curveTall + g.height(speedDetailRows, curveOver)
}

func (a *App) speedWidth() float32 {
	read := a.speedReadout()
	wide := textWidth(speedTitle, sizeCaption) + gapLoose + textWidth(speedText(read), sizeCaption)
	if first := firstToken(read.FirstToken); first != "" {
		wide += gapLoose + endsIcon + endsGap + textWidth(first, sizeCaption)
	}
	return wide
}

// speedChart draws only on changes to measured replies. Its tooltip reads
// the original points rather than the smoothed path.
func (a *App) speedChart(tall float32) ui.Element {
	curve := a.usage.speedCurve
	at := ui.NewSignal(-1)
	box := ui.Box().Label("Speed curve").Style(s.Width(s.Fill), s.Height(tall), s.NoShrink(true))
	box.Draw(a.paintSpeed)
	ui.WatchFunc(curve.Get, func(_, _ []speedPoint) { box.Repaint() }, slices.Equal)
	box.OnPointerMove(func(x, _ float32) { at.Set(turnAt(x, box.LayoutBounds().W, len(curve.Peek()))) })
	box.OnHover(func(in bool) {
		if !in {
			at.Set(-1)
		}
	})
	return box.Tooltip(func() string { return speedTip(curve.Get(), at.Get()) })
}

func (a *App) paintSpeed(p *ui.Painter, r ui.Rect) {
	curve := a.usage.speedCurve.Peek()
	// [CONTRACT] a live estimate alone has no completed points to plot.
	if len(curve) == 0 {
		return
	}
	peak := curve[0].TokensPerSec
	for _, point := range curve[1:] {
		peak = max(peak, point.TokensPerSec)
	}
	ys := make([]float32, len(curve))
	for i, point := range curve {
		ys[i] = r.Y + curvePad + (r.H-2*curvePad)*(1-float32(point.TokensPerSec/peak))
	}
	p.StrokePath(curvePath(ys, r.X+curveEdge, r.W-2*curveEdge), curveStroke, a.look.running)
}

func speedTip(curve []speedPoint, at int) string {
	if len(curve) == 0 {
		return ""
	}
	if at < 0 {
		at = len(curve) - 1
	}
	point := curve[min(at, len(curve)-1)]
	ttft := firstToken(point.FirstToken)
	if ttft == "" {
		ttft = "—"
	}
	return fmt.Sprintf("Turn %d · %s · TTFT %s · %d out", point.Turn, knownSpeed(point.TokensPerSec), ttft, point.Output)
}
