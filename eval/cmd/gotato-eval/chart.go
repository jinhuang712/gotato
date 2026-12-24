package main

import (
	"cmp"
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/eval/trace"
)

// The geometry of a chart, in the units of its viewBox.
const (
	chartWidth   = 680.0
	chartHeight  = 190.0
	marginLeft   = 60.0
	marginRight  = 12.0
	marginTop    = 10.0
	marginBottom = 26.0
	// axisY is where the x axis stands.
	axisY     = chartHeight - marginBottom
	gridLines = 4
	// maxDots is the most requests a series shows a dot per request for.
	maxDots = 80
)

// trialView is what a chart shows of one trial besides its values: who it
// is, its color, its marks and where its prompts start.
type trialView struct {
	trial int
	// side is the run the trial belongs to on a page of two, else empty.
	side  string
	color string
	// requests is how many requests the trial made.
	requests int
	marks    []trace.Mark
	prompts  []promptStart
}

// name is how a mark or a dot names the trial: "trial 2", or "A trial 2"
// on a page of two runs.
func (v trialView) name() string {
	return strings.TrimSpace(v.side + " trial " + strconv.Itoa(v.trial))
}

// legendLabel is the trial's entry in the legend: its side on a page of two
// runs, else its name.
func (v trialView) legendLabel() string { return cmp.Or(v.side, v.name()) }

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
	height := axisY - marginTop
	return marginTop + height*(1-v/s.top)
}

// scaleOf fits a scale to the trials' values of c.
func scaleOf(c curve, values [][]*float64) scale {
	s, high := scale{top: c.top}, 0.0
	for _, trial := range values {
		s.requests = max(s.requests, len(trial))
		for _, v := range trial {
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
	// edgeGap is how far a mark that no two requests hold between them stands
	// from the first or the last.
	edgeGap = 3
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

// writeChart writes the trials' values of a curve as an SVG chart: its axes, the marks and
// prompt ticks of each trial, and a line per trial with a dot per request,
// each dot naming its value on hover.
func writeChart(b *strings.Builder, c curve, values [][]*float64, views []trialView) {
	s := scaleOf(c, values)
	fmt.Fprintf(b, `<svg class="chart" viewBox="0 0 %.0f %.0f" role="img" aria-label="%s over the request number">`,
		chartWidth, chartHeight, html.EscapeString(c.title))
	writeAxes(b, s, c.format)
	for _, v := range views {
		writeMarks(b, s, v)
	}
	for i, trial := range values {
		writeSeries(b, s, series{values: trial, color: views[i].color, name: views[i].name(), format: c.format})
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

// markLook is how a kind of mark is drawn: its name in the legend, and its
// dash.
type markLook struct {
	kind       trace.MarkKind
	name, dash string
}

// markLooks are the kinds of marks, in the order of the legend.
var markLooks = []markLook{
	{trace.MarkCompaction, "compaction", "6 3"},
	{trace.MarkCompactionFailed, "compaction that failed", "1 4"},
	{trace.MarkLargeResult, "Tool Result over one page", "2 3"},
}

// markStyle is the style that tells the kinds of marks apart.
func markStyle() string {
	var b strings.Builder
	for _, look := range markLooks {
		fmt.Fprintf(&b, ".mark.%s{stroke-dasharray:%s}", look.kind, look.dash)
	}
	return b.String()
}

// markText is what a mark says on hover.
func markText(m trace.Mark) string {
	switch m.Kind {
	case trace.MarkCompaction:
		return "compaction"
	case trace.MarkCompactionFailed:
		return "compaction that failed, " + cmp.Or(m.Cause, "with no cause")
	case trace.MarkLargeResult:
		return fmt.Sprintf("Tool Result of %s bytes from %s", thousands(float64(m.Bytes)), m.Tool)
	}
	return "a mark of the unknown kind " + string(m.Kind)
}

// place is where among the trial's requests m stands, on hover.
func (v trialView) place(m trace.Mark) string {
	if m.Before >= v.requests {
		return "after the last request"
	}
	return fmt.Sprintf("before request %d", m.Before+1)
}

// writeMarks writes a trial's marks as vertical lines between the requests
// they came between, or beside the first or the last, and its prompts' starts
// as ticks under the axis in its color.
func writeMarks(b *strings.Builder, s scale, v trialView) {
	for _, m := range v.marks {
		// A mark before the first request or after the last stands beside it,
		// or the chart would cut it off.
		x := min(max(s.x(float64(m.Before)+between), marginLeft-edgeGap), chartWidth-marginRight+edgeGap)
		fmt.Fprintf(b, `<line class="mark %s" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"><title>%s, %s: %s</title></line>`,
			html.EscapeString(string(m.Kind)), x, marginTop, x, axisY, html.EscapeString(v.name()), v.place(m), html.EscapeString(markText(m)))
	}
	for _, p := range v.prompts {
		x := s.x(float64(p.request) + between)
		fmt.Fprintf(b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" style="stroke:%s;stroke-width:2"><title>%s: prompt %d starts at request %d</title></line>`,
			x, axisY, x, axisY+promptTick, v.color, html.EscapeString(v.name()), p.prompt, p.request+1)
	}
}

// promptStart is the first request of a prompt.
type promptStart struct {
	// request is the request's index, and prompt the prompt's number.
	request, prompt int
}

// promptStarts is the first request of each prompt past the first.
func promptStarts(requests []trace.Request) []promptStart {
	var starts []promptStart
	for i := 1; i < len(requests); i++ {
		if requests[i].Prompt != requests[i-1].Prompt {
			starts = append(starts, promptStart{request: i, prompt: requests[i].Prompt})
		}
	}
	return starts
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
