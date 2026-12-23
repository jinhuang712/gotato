package window

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	s "github.com/egoist/mygo/style"
)

// The sizes of the two charts of the Cost view, in points.
const (
	costSumTall = 184
	costBarTall = 150
	// costGutter has room for $0.125.
	costGutter = 46
	// costRead is the least room of an amount in a heading, and costLegend that
	// of one in the legend, so that neither moves its neighbors as the cursor
	// moves.
	costRead   = 60
	costLegend = 44
	// contentStroke is the width of the line of a content, which is thinner than
	// that of the total.
	contentStroke = 1.6
	// peakMost is the widest the name of the peak gets.
	peakMost = 230
	// costBarGap is the room between two parts of a bar, and barRound its
	// corners, which take no more than barRoundShare of the bar's width.
	costBarGap    = 0.6
	barRound      = 1.5
	barRoundShare = 0.25
	// barVeil is how much the ground covers the bars beside the cursor's.
	barVeil = 0.62
	// failedDot is the mark over the bar of a failed compaction, and failedOver
	// the room between the two.
	failedDot  = 2.8
	failedOver = 6
)

var iconRising = icon(`<path d="M2.5 12.5 6.4 8.4l2.4 2.2 4.7-5.8"/><path d="M10.4 4.5h3.3v3.3"/>`)

// tokenInk is the color of a kind of token, as the card has it.
func (v *costView) tokenInk(kind int) s.Color {
	return v.a.look.parts[[tokenKinds]int{costInks[costCached], costInks[costInput], partNotices, costInks[costOutput]}[kind]]
}

// costPane is how the charts are arranged: by the room and by what the amounts
// are.
type costPane struct {
	trendLayout
	costForm
}

// legendEntry names what is drawn in a color, with its amount in the request
// under the cursor.
type legendEntry struct {
	name   string
	ink    s.Color
	amount func(costRequest) float64
}

// charts builds the running sums and the bars of the requests, which share the
// cursor. bars builds the part with the bars around what it is given.
func (v *costView) charts(layout ui.Reader[trendLayout], bars func(build func())) {
	pane := func() costPane { return costPane{layout.Get(), v.form.Get()} }
	ui.Shortcut(0, ui.KeyEnter, v.enter)
	trendCharts("Cost charts", v.spoken, v.step, v.cursor.leave, func() {
		ui.DynamicOn(pane, func(p costPane) {
			title := trendTitle{mark: iconRising, ink: v.a.look.running, name: "Cost over time", read: v.sum, least: costRead, note: v.moment}
			if !p.priced {
				title.name = "Tokens over time"
			}
			v.a.trendHeading(title, p.trendLayout, 0, v.peakButton)
		})
		type contentPane struct {
			costPane
			order contentOrder
		}
		ui.DynamicOn(func() contentPane { return contentPane{pane(), v.series.Get().order()} }, func(p contentPane) { v.contentLegend(p.costPane, p.order.kinds()) })
		v.chart(trendChart{name: "Cumulative chart", least: costSumTall, most: costSumTall, room: trendRoom{costGutter, costGutter, trendFoot}, paint: v.paintSums, cursor: v.paintSumCursor})
		bars(func() {
			ui.DynamicOn(pane, func(p costPane) {
				title := trendTitle{mark: usageMark, ink: v.a.look.text2, name: "Per request", read: v.one, note: v.named, cuts: true}
				v.a.trendHeading(title, p.trendLayout, 0, func() { v.legend(p) })
			})
			v.chart(trendChart{name: "Per request chart", least: costBarTall, most: costBarTall, room: trendRoom{costGutter, costGutter, trendAxisFoot}, paint: v.paintBars, cursor: v.paintBarCursor})
		})
	})
}

func (v *costView) chart(c trendChart) {
	at := func(f float32) int { return v.plot.Peek().place(f) }
	c.reads = func() { v.plot.Get() }
	c.follows = func() {
		c.reads()
		v.cursor.at()
	}
	c.move = func(f float32) { v.cursor.move(at(f)) }
	c.press = func(f float32) { v.toggle(at(f)) }
	c.build()
}

// peakButton names the request with the highest amount and leads to it.
func (v *costView) peakButton() {
	a := v.a
	peak := func() costRequest {
		series := v.series.Get()
		return series.at(series.peak)
	}
	ui.ButtonBase().Key("cost-peak").Label("Peak request").Tooltip("Open the request with the highest amount").
		Style(s.Height(controlHeight), s.MinWidth(0), s.Padding(0, gapTight), s.Margin(0, -gapTight, 0, 0), s.Radius(radiusPick), s.Gap(gapTight), ground).
		OnClick(func() { v.unfold(v.series.Peek().peak) }).
		Children(func() {
			a.figuresOf(func() string { return "Peak · " + v.name(peak()).title }, a.look.text2).Style(s.NoShrink(false), s.Shrink(1), s.MinWidth(0), s.MaxWidth(peakMost))
			a.figuresOf(func() string { return v.series.Get().text(peak().amount) }, a.look.text).Style(s.FontWeight(weightMedium))
			a.mark(iconRight, a.look.muted, trendFigureIcon)
		})
}

// legend names the parts of a bar.
func (v *costView) legend(p costPane) {
	var entries []legendEntry
	for _, kind := range v.series.Peek().kinds() {
		entries = append(entries, legendEntry{tokenNames[kind], v.tokenInk(kind), func(r costRequest) float64 { return r.amounts[kind] }})
	}
	v.legendRow(p, entries)
}

// contentLegend names the lines under the total, over their chart. All kinds
// together are too long for one line of a stacked view.
func (v *costView) contentLegend(p costPane, kinds []int) {
	p.paired = p.paired || p.stacked && len(kinds) == contentKinds
	var entries []legendEntry
	for _, kind := range kinds {
		entries = append(entries, legendEntry{contentNames[kind], v.a.look.contents[kind], func(r costRequest) float64 { return r.contents[kind] }})
	}
	row := ui.Row().Key("content-legend").Style(s.NoShrink(true))
	if p.stacked {
		row.Style(s.Margin(0, 0, 0, -gapTight))
	}
	row.Children(func() { v.legendRow(p, entries) })
}

// legendRow builds the entries of a legend side by side. A narrow view has them
// in pairs.
func (v *costView) legendRow(p costPane, entries []legendEntry) {
	row, each := ui.Row().Style(s.Gap(legendApart), s.NoShrink(true)), s.Of(s.NoShrink(true))
	if p.stacked {
		row.Style(s.Padding(0, 0, 0, gapTight))
	}
	if p.paired {
		row.Style(s.Grow(1), s.Wrap(true), s.Gap(0), s.Padding(0, 0, gapTight, gapTight))
		each = s.Of(s.Width(s.Percent(percent*half)), s.Height(trendFigureHead))
	}
	row.Children(func() {
		for i, entry := range entries {
			cell := ui.Row().Key(entry.name).Style(s.Gap(gapTight), each)
			if p.paired && i%2 == 0 {
				cell.Style(s.Padding(0, 2*legendTight, 0, 0))
			}
			cell.Children(func() { v.legendPart(p, entry) })
		}
	})
}

// legendPart builds one entry of a legend.
func (v *costView) legendPart(p costPane, entry legendEntry) {
	a := v.a
	trendDot(entry.ink)
	a.figures(entry.name, a.look.text2)
	ui.Show(func() bool { _, on := v.under(); return on }, func() {
		if p.paired {
			ui.Spacer()
		}
		a.figuresOf(func() string {
			r, _ := v.under()
			return v.series.Get().text(entry.amount(r))
		}, a.look.text).Style(s.FontWeight(weightMedium), s.MinWidth(costLegend), s.TextAlign(s.End))
	})
}

func (v *costView) paintSums(p *ui.Painter, r, box ui.Rect) {
	plot := v.plot.Peek()
	v.a.paintValues(p, r, amountTicks(plot.sums, costSumTicks))
	plot.curve.paint(p, r, v.a.look.running, trendWidth(box.W))
	for kind, curve := range plot.contents {
		if curve != nil {
			curve.paint(p, r, v.a.look.contents[kind], contentStroke)
		}
	}
}

func (v *costView) paintSumCursor(p *ui.Painter, r ui.Rect) {
	plot := v.plot.Peek()
	place, on := v.cursor.peek()
	if !on {
		place = len(plot.requests)
	}
	if place == 0 {
		return
	}
	x := chart.X(r, plot.xs[place-1])
	if on {
		v.a.paintCursorLine(p, r, x)
		for kind, curve := range plot.contents {
			if curve != nil {
				v.a.paintCursorDot(p, x, chart.Y(r, curve.ys[place-1]), v.a.look.contents[kind])
			}
		}
	}
	v.a.paintCursorDot(p, x, chart.Y(r, plot.curve.ys[place-1]), v.a.look.running)
}

func (v *costView) paintBars(p *ui.Painter, r, box ui.Rect) {
	plot := v.plot.Peek()
	v.a.paintValues(p, r, amountTicks(plot.bars, costBarTicks))
	v.a.paintAxis(p, r, box, plot.labels(r.W, v.a.now.zone()))
	for _, place := range plot.columns(r.W) {
		v.paintBar(p, r, place)
	}
}

// paintBar draws the bar of a request, its kinds of token on each other, and the
// mark over that of a compaction that failed.
func (v *costView) paintBar(p *ui.Painter, r ui.Rect, place int) {
	plot := v.plot.Peek()
	request, column := plot.at(place), plot.column(r, place)
	level, y := 0.0, chart.Y(r, 0)
	for kind, amount := range request.amounts {
		level += amount
		top := chart.Y(r, plot.bars.At(level))
		if tall := y - top; tall > 0 {
			p.Fill(ui.Rect{X: column.X, Y: top, W: column.W, H: max(tall-costBarGap, tall*half)}, v.tokenInk(kind), min(barRound, column.W*barRoundShare))
		}
		y = top
	}
	if request.turn.Failed {
		paintDot(p, column.X+column.W/2, y-failedOver, failedDot, v.a.look.warn)
	}
}

// paintBarCursor fades the bars beside that of the request under the cursor,
// which it draws in the place it shares with others.
func (v *costView) paintBarCursor(p *ui.Painter, r ui.Rect) {
	place, on := v.cursor.peek()
	if !on {
		return
	}
	over := ui.Rect{X: r.X, Y: r.Y - trendTop, W: r.W, H: r.H + trendTop}
	column := v.plot.Peek().column(over, place)
	p.Fill(over, v.a.look.canvas.Alpha(barVeil), 0)
	p.Fill(column, v.a.look.canvas, 0)
	v.paintBar(p, r, place)
}
