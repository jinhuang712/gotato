package window

import (
	"math"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	s "github.com/egoist/mygo/style"
)

// The sizes of the two charts, in points.
const (
	speedNarrow     = 540
	speedGutter     = 39
	speedGutterThin = 30
	speedTop        = 9
	speedEdge       = 9
	speedFoot       = 8
	speedAxisFoot   = 26
	speedLabelGap   = 10
	speedLabelSize  = 11
	speedHeadTall   = 29
	speedHeadIcon   = 17
	speedReadSize   = 18
	speedReadLeast  = 88
	speedPlotOver   = 10
	speedApart      = 11
	// The least and the most height of each chart.
	rateLeast  = 153
	rateMost   = 308
	delayLeast = 133
	delayMost  = 267
	// gapMark is the least width of a gap that is marked at its foot.
	gapMark     = 17
	gapMarkTall = 7
	// gapMarkLean is how far each of its strokes leans, gapMarkApart the room
	// between the two, and gapMarkFoot the room under them.
	gapMarkLean  = 3
	gapMarkApart = 4
	gapMarkFoot  = 2
)

// speedChart is what tells the two charts of the view apart: how high each is
// at least and at most, and the foot that leaves room for the shared axis.
type speedChart struct {
	metric      speedMetric
	title, unit string
	mark        *ui.SVG
	ink         s.Color
	least, most float32
	foot        float32
	// over is the room over its heading.
	over float32
}

var iconPulse = icon(`<path d="M1.5 8.8h3l2-5.6 2.7 9.6 2-6 1.3 2h2"/>`)

func (a *App) speedCharts() [speedMetrics]speedChart {
	return [...]speedChart{
		{metric: speedRate, title: "Output speed", unit: "tok/s", mark: iconPulse, ink: a.look.running, least: rateLeast, most: rateMost, foot: speedFoot},
		{metric: speedDelay, title: "First token", unit: "s", mark: clockIcon, ink: a.look.parts[2], least: delayLeast, most: delayMost, foot: speedAxisFoot, over: speedApart},
	}
}

// charts builds the two charts. They share the cursor, which the pointer, a
// click and the arrow keys move, and which goes back to the latest reply as the
// pointer leaves them.
func (v *speedView) charts(layout ui.Reader[speedLayout]) {
	ui.Shortcut(0, ui.KeyLeft, func() { v.step(-1) })
	ui.Shortcut(0, ui.KeyRight, func() { v.step(1) })
	ui.Column().Key("speed-charts").Label("Speed charts").Value(v.spoken).Focusable().FocusRing(false).Style(s.Grow(1), s.NoShrink(true), s.Gap(speedPlotOver)).
		OnHover(func(in bool) {
			if !in {
				v.point(speedPick{})
			}
		}).
		Children(func() {
			for _, c := range v.a.speedCharts() {
				ui.DynamicOn(layout.Get, func(l speedLayout) { v.heading(c, l) })
				v.chart(c)
			}
		})
}

// heading builds the name of a chart, its reading and its reference lines. A
// narrow view puts the lines under the name.
func (v *speedView) heading(c speedChart, l speedLayout) {
	line := s.Of(s.MinHeight(speedHeadTall), s.NoShrink(true), s.Gap(gapLoose))
	if !l.stacked {
		ui.Row().Style(line, s.Margin(c.over, 0, 0, 0)).Children(func() {
			v.title(c, l)
			ui.Spacer()
			v.references(c)
		})
		return
	}
	ui.Column().Style(s.NoShrink(true), s.Margin(c.over, 0, 0, 0)).Children(func() {
		ui.Row().Style(line).Children(func() { v.title(c, l) })
		ui.Row().Style(line, s.Margin(0, 0, 0, -gapTight)).Children(func() { v.references(c) })
	})
}

func (v *speedView) title(c speedChart, l speedLayout) {
	a := v.a
	a.mark(c.mark, c.ink, speedHeadIcon)
	contextHeading(c.title)
	if l.stacked {
		ui.Spacer()
	}
	ui.Row().Style(s.Align(s.Baseline), s.Gap(gapTight-2), s.Margin(0, 0, 0, gapTight), s.When(func() bool { return !l.stacked }, s.MinWidth(speedReadLeast))).Children(func() {
		read := func() string { return v.reading(c.metric) }
		ui.Text(read).Label(func() string { return c.title + " " + read() }).
			Style(s.FontSize(speedReadSize), s.FontWeight(weightMedium), s.TextColor(func() s.Color {
				if read() == notKnown {
					return a.look.muted
				}
				return a.look.text
			}), s.LetterSpacing(trendTrack), s.FontFeatures("tnum"), s.SingleLine(true))
		ui.Show(func() bool { return read() != notKnown }, func() { a.figures(c.unit, a.look.text2) })
	})
}

func (v *speedView) references(c speedChart) {
	value := func(of func(speedFigures) speedValues) func() string {
		return func() string { return metricText(c.metric, of(v.shown.Get().speedFigures)[c.metric]) }
	}
	on := v.lines[c.metric]
	v.a.referenceToggle(averageLine, c.title, on.average, value(func(f speedFigures) speedValues { return f.average }))
	v.a.referenceToggle(medianLine, c.title, on.median, value(func(f speedFigures) speedValues { return f.median }))
}

// chart builds the drawing of one measure, and the cursor over it as an element
// of its own, so that the pointer repaints no curve.
func (v *speedView) chart(c speedChart) {
	drawing := ui.Box().Label(c.title+" chart").Style(s.Grow(c.most), s.NoShrink(true), s.MinHeight(c.least), s.MaxHeight(c.most), s.Cursor(s.CursorCrosshair))
	drawing.Draw(func(p *ui.Painter, r ui.Rect) { v.paint(p, r, c) })
	ui.Effect(func() {
		v.plot.Get()
		v.lines[c.metric].average.Get()
		v.lines[c.metric].median.Get()
		drawing.Repaint()
	})
	at := func(x float32) speedPick {
		r := speedArea(ui.Rect{W: drawing.LayoutBounds().W}, c)
		return v.plot.Peek().at((x - r.X) / r.W)
	}
	drawing.OnPointerMove(func(x, _ float32) { v.point(at(x)) })
	drawing.OnPointer(func(e ui.PointerEvent) {
		if e.Kind == ui.PointerPress && e.Button == 0 {
			v.pin(at(e.X))
		}
	})
	drawing.Children(func() {
		over := ui.Box().PassThrough(true).Style(s.Width(s.Fill), s.Height(s.Fill))
		over.Draw(func(p *ui.Painter, r ui.Rect) { v.paintCursor(p, r, c) })
		ui.Effect(func() {
			v.plot.Get()
			v.pick.Get()
			v.pinned()
			over.Repaint()
		})
	})
}

// speedArea is the part of a chart's box that the curve takes: past the values
// of the vertical axis and over the shared one.
func speedArea(r ui.Rect, c speedChart) ui.Rect {
	left := float32(speedGutter)
	if r.W < speedNarrow {
		left = speedGutterThin
	}
	return ui.Rect{X: r.X + left, Y: r.Y + speedTop, W: max(r.W-left-speedEdge, 1), H: r.H - speedTop - c.foot}
}

func (v *speedView) paint(p *ui.Painter, box ui.Rect, c speedChart) {
	plot, r := v.plot.Peek(), speedArea(box, c)
	for _, t := range plot.scale[c.metric].Ticks(speedTicks) {
		v.a.paintTick(p, t.Label, r.X-speedLabelGap, chart.Y(r, t.At), s.End)
	}
	if c.foot == speedAxisFoot {
		v.paintAxis(p, r, box)
	}
	v.paintLines(p, r, c)
	if plot.byTime {
		v.paintGapMarks(p, r)
	}
	width := float32(trendStroke)
	if box.W < speedNarrow {
		width = trendStrokeThin
	}
	plot.curve[c.metric].paint(p, r, c.ink, width)
}

// paintTick writes one value of an axis, centered on y, and at x as align says.
func (a *App) paintTick(p *ui.Painter, label string, x, y float32, align s.Alignment) float32 {
	text := p.ShapeText(label, s.Of(s.FontSize(speedLabelSize), s.FontFeatures("tnum")), 0)
	switch align {
	case s.End:
		x -= text.Width
	case s.Center:
		x -= text.Width / 2
	}
	p.Text(text, x, y-text.Height/2, a.look.text2)
	return text.Width
}

func (v *speedView) paintAxis(p *ui.Painter, r, box ui.Rect) {
	y := box.Y + box.H - speedLabelSize/2
	half := p.ShapeText("00:00", s.Of(s.FontSize(speedLabelSize)), 0).Width / 2
	for _, t := range v.plot.Peek().labels(r.W, v.a.zone()) {
		x := chart.X(r, t.At)
		if x+half > box.X+box.W {
			v.a.paintTick(p, t.Label, box.X+box.W, y, s.End)
			continue
		}
		v.a.paintTick(p, t.Label, x, y, s.Center)
	}
}

func (v *speedView) paintLines(p *ui.Painter, r ui.Rect, c speedChart) {
	shown, on := v.shown.Peek(), v.lines[c.metric]
	draw := func(l trendReference, on bool, value float64) {
		// A measure no reply has gives no line.
		if on && !math.IsNaN(value) {
			y := chart.Y(r, v.plot.Peek().scale[c.metric].At(value))
			l.paint(p, r, y, referenceStroke, v.a.look.text2.Alpha(l.ink))
		}
	}
	draw(averageLine, on.average.Peek(), shown.average[c.metric])
	draw(medianLine, on.median.Peek(), shown.median[c.metric])
}

// paintGapMarks marks the gaps wide enough for it with two strokes at the foot.
func (v *speedView) paintGapMarks(p *ui.Painter, r ui.Rect) {
	plot := v.plot.Peek()
	for i := plot.gapFirst; i < plot.gapPast; i++ {
		from, to := plot.span(i)
		if (to-from)*r.W < gapMark {
			continue
		}
		x, y := chart.X(r, (from+to)/2)-gapMarkApart, r.Y+r.H-gapMarkFoot
		path := (&ui.Path{}).MoveTo(x, y).LineTo(x+gapMarkLean, y-gapMarkTall).
			MoveTo(x+gapMarkApart, y).LineTo(x+gapMarkApart+gapMarkLean, y-gapMarkTall)
		p.StrokePath(path, cursorLine, v.a.look.muted)
	}
}

func (v *speedView) paintCursor(p *ui.Painter, box ui.Rect, c speedChart) {
	plot, at, r := v.plot.Peek(), v.pick.Peek(), speedArea(box, c)
	switch at.kind {
	case pickGap:
		from, to := plot.span(at.index)
		v.a.paintCursorSpan(p, r, chart.X(r, from), chart.X(r, to))
	case pickReply:
		x := chart.X(r, plot.xs[at.index-plot.first])
		if at != plot.latest() || v.pinned() {
			v.a.paintCursorLine(p, r, x)
		}
		if value := plot.samples[at.index].value[c.metric]; !math.IsNaN(value) {
			v.a.paintCursorDot(p, x, chart.Y(r, plot.scale[c.metric].At(value)), c.ink)
		}
	}
}
