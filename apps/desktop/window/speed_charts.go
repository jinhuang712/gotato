package window

import (
	"math"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	s "github.com/egoist/mygo/style"
)

// The sizes of the two charts, in points.
const (
	speedReadLeast  = 88
	speedGutter     = 39
	speedGutterThin = 30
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
	room        trendRoom
	// over is the room over its heading.
	over float32
}

var iconPulse = icon(`<path d="M1.5 8.8h3l2-5.6 2.7 9.6 2-6 1.3 2h2"/>`)

func (v *speedView) speedCharts() [speedMetrics]speedChart {
	return [...]speedChart{
		{
			metric: speedRate, title: "Output speed", unit: "tok/s", mark: iconPulse, ink: v.look.running,
			least: rateLeast, most: rateMost, room: trendRoom{speedGutter, speedGutterThin, trendFoot},
		},
		{
			metric: speedDelay, title: "First token", unit: "s", mark: clockIcon, ink: v.look.parts[partSegments],
			least: delayLeast, most: delayMost, room: trendRoom{speedGutter, speedGutterThin, trendAxisFoot}, over: trendApart,
		},
	}
}

// charts builds the two charts. They share the cursor, which the pointer, a
// click and the arrow keys move, and which goes back to the latest reply as the
// pointer leaves them.
func (v *speedView) charts(layout ui.Reader[trendLayout]) {
	trendCharts("Speed charts", v.spoken, v.step, v.cursor.leave, func() {
		for _, c := range v.speedCharts() {
			title := trendTitle{mark: c.mark, ink: c.ink, name: c.title, unit: c.unit, least: speedReadLeast, read: func() string { return v.reading(c.metric) }}
			ui.DynamicOn(layout.Get, func(l trendLayout) { v.trendHeading(title, l, c.over, func() { v.references(c) }) })
			v.chart(c)
		}
	})
}

func (v *speedView) references(c speedChart) {
	value := func(of func(speedFigures) speedValues) func() string {
		return func() string { return metricText(c.metric, of(v.shown.Get().speedFigures)[c.metric]) }
	}
	on := v.lines[c.metric]
	v.referenceToggle(averageLine, c.title, on.average, value(func(f speedFigures) speedValues { return f.average }))
	v.referenceToggle(medianLine, c.title, on.median, value(func(f speedFigures) speedValues { return f.median }))
}

// chart builds the drawing of one measure.
func (v *speedView) chart(c speedChart) {
	at := func(f float32) speedPick { return v.plot.Peek().at(f) }
	trendChart{
		name: c.title + " chart", least: c.least, most: c.most, room: c.room,
		reads: func() {
			v.plot.Get()
			v.lines[c.metric].average.Get()
			v.lines[c.metric].median.Get()
		},
		follows: func() {
			v.plot.Get()
			v.pick.Get()
			v.cursor.pinned()
		},
		paint:  func(p *ui.Painter, r, box ui.Rect) { v.paint(p, r, box, c) },
		cursor: func(p *ui.Painter, r ui.Rect) { v.paintCursor(p, r, c) },
		move:   func(f float32) { v.cursor.move(at(f)) },
		press:  func(f float32) { v.cursor.press(at(f)) },
	}.build()
}

func (v *speedView) paint(p *ui.Painter, r, box ui.Rect, c speedChart) {
	plot := v.plot.Peek()
	v.paintValues(p, r, plot.scale[c.metric].Ticks(speedTicks))
	if c.room.foot == trendAxisFoot {
		v.paintAxis(p, r, box, plot.labels(r.W, v.now.zone()))
	}
	v.paintLines(p, r, c)
	if plot.byTime {
		v.paintGapMarks(p, r)
	}
	plot.curve[c.metric].paint(p, r, c.ink, trendWidth(box.W))
}

func (v *speedView) paintLines(p *ui.Painter, r ui.Rect, c speedChart) {
	shown, on := v.shown.Peek(), v.lines[c.metric]
	draw := func(l trendReference, on bool, value float64) {
		// A measure no reply has gives no line.
		if on && !math.IsNaN(value) {
			y := chart.Y(r, v.plot.Peek().scale[c.metric].At(value))
			l.paint(p, r, y, referenceStroke, v.look.text2.Alpha(l.ink))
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
		p.StrokePath(path, cursorLine, v.look.muted)
	}
}

func (v *speedView) paintCursor(p *ui.Painter, r ui.Rect, c speedChart) {
	plot, at := v.plot.Peek(), v.pick.Peek()
	switch at.kind {
	case pickGap:
		from, to := plot.span(at.index)
		v.paintCursorSpan(p, r, chart.X(r, from), chart.X(r, to))
	case pickReply:
		x := chart.X(r, plot.xs[at.index-plot.first])
		if at != plot.latest() || v.cursor.pinned() {
			v.paintCursorLine(p, r, x)
		}
		if value := plot.samples[at.index].value[c.metric]; !math.IsNaN(value) {
			v.paintCursorDot(p, x, chart.Y(r, plot.scale[c.metric].At(value)), c.ink)
		}
	}
}
