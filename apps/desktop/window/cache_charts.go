package window

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	s "github.com/egoist/mygo/style"
)

// The sizes of the two charts of the Cache view, in points.
const (
	hitLeast   = 150
	hitMost    = 306
	inputLeast = 150
	inputMost  = 282
	// cacheGutter has room for 100%.
	cacheGutter = 40
	// hitRead is the least room of the hit rate in its heading, and legendRead
	// that of a count in the legend, so that neither moves its neighbors as the
	// cursor moves.
	hitRead    = 60
	legendRead = 42
	// legendApart is the room between two names of the legend, and legendTight
	// that in a narrow view.
	legendApart = 16
	legendTight = 10
	// The size and the line of the ring on a miss, on the curve and beside its
	// name.
	ringRadius = 4.1
	ringLine   = 1.8
	ringMark   = 9
)

// kindInk is the color of a kind of input in the stack.
func (a *App) kindInk(kind int) s.Color {
	return [3]s.Color{a.look.running, a.look.parts[5], a.look.parts[1]}[kind]
}

// missInk is the color of the rings on the misses.
func (a *App) missInk() s.Color { return a.kindInk(kindFresh) }

// charts builds the two charts, which share the cursor.
func (v *cacheView) charts(layout ui.Reader[trendLayout]) {
	a := v.a
	trendCharts("Cache charts", v.spoken, v.step, v.cursor.leave, func() {
		rate := trendTitle{mark: iconPulse, ink: a.look.running, name: "Hit rate", read: v.rate, least: hitRead, note: v.moment}
		ui.DynamicOn(layout.Get, func(l trendLayout) { a.trendHeading(rate, l, 0, func() { v.controls(l) }) })
		v.chart(trendChart{name: "Hit rate chart", least: hitLeast, most: hitMost, room: trendRoom{cacheGutter, cacheGutter, trendFoot}, paint: v.paintRate, cursor: v.paintRateCursor})
		input := trendTitle{mark: menuLayers, ink: a.look.text2, name: "Input tokens", read: v.input}
		ui.DynamicOn(layout.Get, func(l trendLayout) { a.trendHeading(input, l, trendApart, func() { v.legend(l) }) })
		v.chart(trendChart{name: "Input tokens chart", least: inputLeast, most: inputMost, room: trendRoom{cacheGutter, cacheGutter, trendAxisFoot}, paint: v.paintInput, cursor: v.paintInputCursor})
	})
}

func (v *cacheView) chart(c trendChart) {
	at := func(f float32) int { return v.plot.Peek().number(f) }
	c.reads = func() {
		v.plot.Get()
		v.rings.Get()
	}
	c.follows = func() {
		c.reads()
		v.cursor.at()
	}
	c.move = func(f float32) { v.cursor.move(at(f)) }
	c.press = func(f float32) { v.cursor.press(at(f)) }
	c.build()
}

// legend names the bands of the stack, each with its tokens while the cursor is
// on a reply.
func (v *cacheView) legend(l trendLayout) {
	a, apart := v.a, float32(legendApart)
	if l.stacked {
		apart = legendTight
	}
	ui.Row().Style(s.Gap(apart), s.NoShrink(true), s.Margin(0, 0, 0, gapTight)).Children(func() {
		ui.DynamicOn(func() bool { return v.series.Get().writes }, func(bool) {
			for _, kind := range v.series.Peek().kinds() {
				ui.Row().Key(kind).Style(s.Gap(gapTight), s.NoShrink(true)).Children(func() {
					trendDot(a.kindInk(kind))
					a.figures(kindNames[kind], a.look.text2)
					ui.Show(func() bool { _, on := v.under(); return on }, func() {
						a.figuresOf(func() string {
							r, _ := v.under()
							return grouped(int(r.kinds[kind].Tokens))
						}, a.look.text).Style(s.FontWeight(weightMedium), s.MinWidth(legendRead), s.TextAlign(s.End))
					})
				})
			}
		})
	})
}

func (v *cacheView) paintRate(p *ui.Painter, r, box ui.Rect) {
	a, plot := v.a, v.plot.Peek()
	a.paintValues(p, r, rateTicks())
	averageLine.paint(p, r, chart.Y(r, float32(plot.rate())), referenceStroke, a.look.text2.Alpha(averageLine.ink))
	plot.rates.paint(p, r, a.look.running, trendWidth(box.W))
	if !v.rings.Peek() {
		return
	}
	for i, reply := range plot.replies {
		if reply.missed {
			x, y := chart.X(r, plot.xs[i]), chart.Y(r, plot.rates.ys[i])
			paintDot(p, x, y, ringRadius, a.look.canvas)
			a.paintRing(p, x, y, ringRadius)
		}
	}
}

func (v *cacheView) paintInput(p *ui.Painter, r, box ui.Rect) {
	plot := v.plot.Peek()
	v.a.paintValues(p, r, plot.scale.Ticks(cacheTicks))
	v.a.paintAxis(p, r, box, plot.labels(r.W))
	for _, kind := range plot.kinds() {
		plot.bands[kind].paint(p, r, v.a.kindInk(kind), trendStrokeThin)
	}
}

// paintRing draws the ring that marks a miss.
func (a *App) paintRing(p *ui.Painter, x, y, radius float32) {
	p.StrokePath((&ui.Path{}).Circle(x, y, radius), ringLine, a.missInk())
}

// marked is the index of the reply both charts mark, and whether the cursor is
// on it. While the cursor is on none it is the last one.
func (v *cacheView) marked() (i int, on bool) {
	number, on := v.cursor.peek()
	plot := v.plot.Peek()
	if on {
		return plot.find(number), true
	}
	return len(plot.replies) - 1, false
}

func (v *cacheView) paintRateCursor(p *ui.Painter, r ui.Rect) {
	plot := v.plot.Peek()
	i, on := v.marked()
	x, ink := chart.X(r, plot.xs[i]), v.a.look.running
	if on {
		v.a.paintCursorLine(p, r, x)
	}
	if on && plot.replies[i].missed && v.rings.Peek() {
		ink = v.a.missInk()
	}
	v.a.paintCursorDot(p, x, chart.Y(r, plot.rates.ys[i]), ink)
}

// paintInputCursor marks the edge of every band of the reply under the cursor,
// and of the last one while there is none.
func (v *cacheView) paintInputCursor(p *ui.Painter, r ui.Rect) {
	plot := v.plot.Peek()
	i, on := v.marked()
	x := chart.X(r, plot.xs[i])
	if on {
		v.a.paintCursorLine(p, r, x)
	}
	for _, kind := range plot.kinds() {
		v.a.paintCursorDot(p, x, chart.Y(r, plot.bands[kind].ys[i]), v.a.kindInk(kind))
	}
}
