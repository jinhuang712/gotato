package main

import (
	"fmt"
	"html"
	"math"
	"strings"

	"github.com/jinhuang712/gotato/eval/trace"
)

// scale maps a request's position, from 1, and a value to the chart.
type scale struct {
	// requests is the most requests of a series.
	requests int
	// top is the value at the top of the y axis.
	top float64
}

// x is where a request's position falls; a position between two requests
// is a fraction.
func (s scale) x(position float64) float64 {
	width := chartWidth - marginLeft - marginRight
	if s.requests <= 1 {
		return marginLeft + width/2
	}
	return marginLeft + (position-1)/float64(s.requests-1)*width
}

// y is where a value falls.
func (s scale) y(v float64) float64 {
	height := chartHeight - marginTop - marginBottom
	return marginTop + height*(1-v/s.top)
}

// bottom is the y of the x axis.
func (s scale) bottom() float64 { return chartHeight - marginBottom }

// scaleOf fits a scale to a curve's values.
func scaleOf(c curve) scale {
	s, high := scale{top: c.fixedMax}, 0.0
	for _, values := range c.series {
		s.requests = max(s.requests, len(values))
		for _, v := range values {
			if v != nil {
				high = max(high, *v)
			}
		}
	}
	if s.top == 0 {
		s.top = niceCeil(high)
	}
	return s
}

// niceSteps are the round multiples of a power of ten an axis ends at; the
// last is the next power.
var niceSteps = []float64{1, 2, 2.5, 5, decade}

// The numbers of the layout of a chart's labels and ticks.
const (
	// decade is the base of the powers an axis is rounded to.
	decade = 10
	// xLabels is about how many request numbers the x axis shows.
	xLabels = 8
	// labelGap is the space between the y axis and its labels, and between
	// the x labels and the chart's bottom.
	labelGap = 6
	// labelRise centers a label's text on its gridline.
	labelRise = 4
	// promptTick is the length of a prompt's tick under the x axis.
	promptTick = 7
	// between is the offset of a position halfway between two requests.
	between = 0.5
)

// niceCeil is the smallest of niceSteps times a power of ten that is at
// least v, or 1 when v is not positive.
func niceCeil(v float64) float64 {
	if v <= 0 {
		return 1
	}
	power := math.Pow(decade, math.Floor(math.Log10(v)))
	for _, f := range niceSteps {
		if f*power >= v {
			return f * power
		}
	}
	return decade * power
}

// writeChart writes one curve as an SVG chart: its axes, the marks and
// prompt ticks of each trial, and a line per trial with a dot per request,
// each dot naming its value on hover.
func writeChart(b *strings.Builder, c curve, views []trialView) {
	s := scaleOf(c)
	fmt.Fprintf(b, `<svg class="chart" viewBox="0 0 %.0f %.0f" role="img" aria-label="%s over the request number">`,
		chartWidth, chartHeight, html.EscapeString(c.title))
	writeAxes(b, s, c.format)
	for _, v := range views {
		writeMarks(b, s, v)
	}
	for i, values := range c.series {
		writeSeries(b, s, series{values: values, color: views[i].color, name: views[i].name(), format: c.format})
	}
	b.WriteString(`</svg>`)
}

// writeAxes writes the gridlines with their values, the x axis, and the
// request numbers under it.
func writeAxes(b *strings.Builder, s scale, format func(float64) string) {
	for i := 0; i <= gridLines; i++ {
		v := s.top * float64(i) / gridLines
		y := s.y(v)
		class := "grid"
		if i == 0 {
			class = "axis"
		}
		fmt.Fprintf(b, `<line class="%s" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/>`, class, marginLeft, y, chartWidth-marginRight, y)
		fmt.Fprintf(b, `<text class="tick" x="%.1f" y="%.1f" text-anchor="end">%s</text>`, marginLeft-labelGap, y+labelRise, html.EscapeString(format(v)))
	}
	step := max(1, int(math.Ceil(niceCeil(float64(s.requests)/xLabels))))
	for n := 1; n <= s.requests; n++ {
		if n != 1 && n%step != 0 && n != s.requests {
			continue
		}
		fmt.Fprintf(b, `<text class="tick" x="%.1f" y="%.1f" text-anchor="middle">%d</text>`, s.x(float64(n)), chartHeight-labelGap, n)
	}
}

// writeMarks writes a trial's marks as vertical lines between the requests
// they came between, and its prompts' starts as ticks under the axis in its
// color.
func writeMarks(b *strings.Builder, s scale, v trialView) {
	for _, m := range v.marks {
		x := s.x(float64(m.Before) + between)
		what := "compaction"
		if m.Kind == trace.MarkLargeResult {
			what = fmt.Sprintf("Tool Result of %s bytes from %s", thousands(float64(m.Bytes)), m.Tool)
		}
		fmt.Fprintf(b, `<line class="mark %s" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"><title>%s, before request %d: %s</title></line>`,
			html.EscapeString(m.Kind), x, marginTop, x, s.bottom(), html.EscapeString(v.name()), m.Before+1, html.EscapeString(what))
	}
	for _, p := range v.prompts {
		x := s.x(float64(p.request) + between)
		fmt.Fprintf(b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" style="stroke:%s;stroke-width:2"><title>%s: prompt %d starts at request %d</title></line>`,
			x, s.bottom(), x, s.bottom()+promptTick, v.color, html.EscapeString(v.name()), p.prompt, p.request+1)
	}
}

// series is one trial's line on a chart, with the color and the name the
// caller gave it.
type series struct {
	values []*float64
	color  string
	name   string
	format func(float64) string
}

// writeSeries writes a trial's values as a line, broken where a value is
// absent, with a dot per request when they are few.
func writeSeries(b *strings.Builder, s scale, sr series) {
	var path strings.Builder
	move := true
	for i, v := range sr.values {
		if v == nil {
			move = true
			continue
		}
		verb := "L"
		if move {
			verb, move = "M", false
		}
		fmt.Fprintf(&path, "%s%.1f %.1f ", verb, s.x(float64(i+1)), s.y(*v))
	}
	if path.Len() == 0 {
		return
	}
	fmt.Fprintf(b, `<path class="line" style="stroke:%s" d="%s"/>`, sr.color, strings.TrimSpace(path.String()))
	if len(sr.values) > maxDots {
		return
	}
	for i, v := range sr.values {
		if v != nil {
			fmt.Fprintf(b, `<circle cx="%.1f" cy="%.1f" r="3" style="fill:%s"><title>%s, request %d: %s</title></circle>`,
				s.x(float64(i+1)), s.y(*v), sr.color, html.EscapeString(sr.name), i+1, html.EscapeString(sr.format(*v)))
		}
	}
}
