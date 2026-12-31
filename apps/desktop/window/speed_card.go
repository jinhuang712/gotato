package window

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// speedTitle names the card of the speed.
const speedTitle = "Speed"

// speedMeasure is a line of the card of the speed: its name, and what it says of
// the latest reading and of the figures of the whole conversation, nothing while
// that is not known.
type speedMeasure struct {
	name string
	text func(now speedReading, whole speedFigures) string
}

var (
	speedLatest   = speedMeasure{"Latest", func(now speedReading, _ speedFigures) string { return now.words() }}
	speedFirst    = speedMeasure{"First token", func(now speedReading, _ speedFigures) string { return latency(now.firstToken) }}
	speedAverage  = speedMeasure{"Average", func(_ speedReading, whole speedFigures) string { return knownSpeed(whole.average[speedRate]) }}
	speedPeak     = speedMeasure{"Peak", func(_ speedReading, whole speedFigures) string { return knownSpeed(whole.peak) }}
	speedAvgFirst = speedMeasure{"Average first token", func(_ speedReading, whole speedFigures) string { return delayText(whole.average[speedDelay]) }}
	speedOutput   = speedMeasure{"Output", func(_ speedReading, whole speedFigures) string { return outputText(whole.output) }}
)

// The lines of the medium card and of the large one, which sets them in two
// columns beside the curve where it is wide.
var (
	speedMedium = []speedMeasure{speedLatest, speedAverage, speedFirst}
	speedLeft   = []speedMeasure{speedLatest, speedAverage}
	speedRight  = []speedMeasure{speedPeak, speedAvgFirst, speedOutput}
	speedLarge  = slices.Concat(speedLeft, speedRight)
)

// outputText writes the tokens of the output, and nothing for none, which is what
// a provider that does not count them says too.
func outputText(output uint64) string {
	if output == 0 {
		return ""
	}
	return grouped(int(output))
}

// delayText writes seconds to the first token, and nothing for a time that is
// not known.
func delayText(seconds float64) string {
	if math.IsNaN(seconds) {
		return ""
	}
	return latency(time.Duration(math.Round(seconds * float64(time.Second))))
}

// iconSpeed is the icon of the speed.
var iconSpeed = icon(`<path d="M3 12a6 6 0 1 1 10 0M8 10l3-4"/><circle cx="8" cy="10" r=".8"/>`)

// speedCard is the card of how fast the model replies: the latest speed and time
// to first token over the curve of the last replies, from the medium size on the
// averages, and in the large one the peak and the output. A speed that was not
// measured is notKnown. A click opens the Speed view.
func speedCard() cardKind {
	return cardKind{
		name: cardSpeed, title: speedTitle, icon: iconSpeed, place: placeSidebar, size: cardSmall,
		body: func(a *App, _ *conversation, card CardPref) { a.cards.speedFace(card) },
		tall: func(_ *App, card CardPref, wide float32) float32 { return speedBody(card, wide) },
		line: func(a *App) float32 { return a.cards.speedWidth() },
		page: cardPage{reports: true, view: func(a *App, _ *conversation, _ string) chartView {
			return newSpeedView(a.now, &a.usage)
		}},
	}
}

func (v *cardsView) speedFace(card CardPref) {
	switch {
	case card.Size == cardMedium:
		v.speedHead()
		ui.Row().Style(s.Margin(listOver, 0, 0, 0), s.Gap(squaresApart), s.NoShrink(true)).Children(func() {
			v.speedCurveBox(hundredSquares.tall()).Style(s.Width(speedBeside))
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() { v.speedTable(mediumGrid, 0, speedMedium) })
		})
	case card.Size == cardLarge:
		v.speedHead()
		v.speedWhole()
	case card.Place == placeComposer:
		lineFaceWith(speedTitle, func() {
			figuresOf(v.nowSpeed, colors.text)
			v.speedClock(endsIcon, latency)
		})
	default:
		cardName(speedTitle, func() { v.speedClock(endsSmall, briefLatency) })
		ui.DynamicOn(v.a.usage.speedNow.Get, func(r speedReading) {
			figure, unit := r.figure()
			cardNumber(figure, unit, colors.text)
		})
		measured := ui.NewMemo(func() bool { return len(v.a.usage.speedCurve.Get()) > 0 })
		cardFoot(func() { ui.Show(measured.Get, func() { v.speedCurveBox(cardHead) }) })
	}
}

// speedBeside is the width of the curve beside the lines of the medium card, in
// points, which leaves the longest of them its room.
const speedBeside = 92

func (v *cardsView) nowSpeed() string {
	return cmp.Or(v.a.usage.speedNow.Get().words(), notKnown)
}

// speedClock builds the time to the first token as says writes it, after a clock,
// and nothing while it is not known.
func (v *cardsView) speedClock(size float32, says func(time.Duration) string) {
	text := ui.NewMemo(func() string { return says(v.a.usage.speedNow.Get().firstToken) })
	ui.Show(func() bool { return text.Get() != "" }, func() {
		ui.Row().Style(s.Gap(endsGap), s.NoShrink(true)).Children(func() {
			iconIn(iconClock, colors.text2, size)
			figuresOf(text.Get, colors.text2)
		})
	})
}

func (v *cardsView) speedHead() {
	headLine(speedTitle, func() {
		v.speedClock(endsIcon, latency)
		figuresOf(v.nowSpeed, colors.text).Style(stressed)
	})
}

// speedWhole puts the curve above the figures in the sidebar, and to their
// left when the card has room for three columns.
func (v *cardsView) speedWhole() {
	wideBox(v.placeGrid(cardSpeed), func(g grid) {
		if g.columns == 1 {
			v.speedCurveBox(g.chartHeight()).Style(s.Margin(curveOver, 0, 0, 0))
			v.speedTable(g, curveOver, speedLarge)
			return
		}
		threeColumns(func() ui.Element { return v.speedCurveBox(speedColumns(g) - curveSide) },
			func() { v.speedTable(g.column(), 0, speedLeft) }, func() { v.speedTable(g.column(), 0, speedRight) })
	})
}

// speedTable builds a line for each of the measures that is known, and for every
// one of them until a reply ended with a speed.
func (v *cardsView) speedTable(g grid, over float32, measures []speedMeasure) {
	values := ui.NewMemoFunc(func() []string {
		now, whole := v.a.usage.speedNow.Get(), v.a.usage.speedWhole.Get().speedFigures
		out := make([]string, len(measures))
		for i, m := range measures {
			out[i] = m.text(now, whole)
			if out[i] == "" && len(v.a.usage.speedCurve.Get()) == 0 {
				out[i] = notKnown
			}
		}
		return out
	}, slices.Equal[[]string])
	ui.Dynamic(func() {
		var lines []tableRow
		for i, m := range measures {
			if value := values.Get()[i]; value != "" {
				lines = append(lines, tableRow{name: m.name, value: value})
			}
		}
		table(g.look(lines), over, lines)
	})
}

// speedColumns is the height of the two columns beside the curve.
func speedColumns(g grid) float32 { return float32(len(speedRight)) * g.tall }

func speedBody(c CardPref, wide float32) float32 {
	if c.Size == cardMedium {
		return besideHundredTall(len(speedMedium))
	}
	g := gridOf(inside(wide))
	if g.columns > 1 {
		return curveSide + speedColumns(g)
	}
	return curveOver + curveTall + g.height(len(speedLarge), curveOver)
}

func (v *cardsView) speedWidth() float32 {
	read := v.a.usage.speedNow.Get()
	wide := textWidth(speedTitle, sizeCaption) + gapLoose + textWidth(v.nowSpeed(), sizeCaption)
	if first := latency(read.firstToken); first != "" {
		wide += gapLoose + endsIcon + endsGap + textWidth(first, sizeCaption)
	}
	return wide
}

// speedCurveBox draws only on changes to measured replies. Its tooltip reads
// the original points rather than the smoothed path.
func (v *cardsView) speedCurveBox(tall float32) ui.Element {
	curve := v.a.usage.speedCurve
	at := ui.NewSignal(-1)
	box := ui.Box().Label("Speed curve").Style(s.Width(s.Fill), s.Height(tall), s.NoShrink(true))
	box.Draw(v.paintSpeed)
	ui.WatchFunc(curve.Get, func(_, _ []speedPoint) { box.Repaint() }, slices.Equal)
	box.OnPointerMove(func(x, _ float32) { at.Set(turnAt(x, box.LayoutBounds().W, len(curve.Peek()))) })
	box.OnHover(func(in bool) {
		if !in {
			at.Set(-1)
		}
	})
	tellValues(box, func() tipWords { return speedTip(curve.Get(), at.Get()) })
	return v.a.room.besideOverview(box)
}

func (v *cardsView) paintSpeed(p *ui.Painter, r ui.Rect) {
	curve := v.a.usage.speedCurve.Peek()
	// [CONTRACT] a live estimate alone has no completed points to plot.
	if len(curve) == 0 {
		return
	}
	peak := curve[0].rate
	for _, point := range curve[1:] {
		peak = max(peak, point.rate)
	}
	ys := make([]float32, len(curve))
	for i, point := range curve {
		ys[i] = r.Y + curvePad + (r.H-2*curvePad)*(1-float32(point.rate/peak))
	}
	p.StrokePath(curvePath(ys, r.X+curveEdge, r.W-2*curveEdge), curveStroke, colors.running)
}

func speedTip(curve []speedPoint, at int) tipWords {
	if len(curve) == 0 {
		return tipWords{}
	}
	if at < 0 {
		at = len(curve) - 1
	}
	point := curve[min(at, len(curve)-1)]
	out := tipWords{lead: "Reply " + strconv.Itoa(point.turn), values: []tipValue{{"Speed", knownSpeed(point.rate)}}}
	if t := latency(point.firstToken); t != "" {
		out.values = append(out.values, tipValue{"First token", t})
	}
	out.values = append(out.values, tipValue{"Output", fmt.Sprint(point.output)})
	return out
}
