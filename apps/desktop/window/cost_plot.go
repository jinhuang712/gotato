package window

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
)

// The shape of the charts of the Cost view.
const (
	// costOver is the room over the highest amount as a share of it, and the
	// ticks are about how many amounts an axis names.
	costOver     = 0.04
	costSumTicks = 2
	costBarTicks = 3
	// barShare is how much of the room of a request its bar takes, barMost the
	// widest it gets, and barLeast the least room of a bar, in points. Requests
	// with less share one, which shows the highest of them.
	barShare = 0.66
	barMost  = 40
	barLeast = 3
	// compactionDash and compactionApart are the dashes of the compactions' line.
	compactionDash  = 4
	compactionApart = 4
	// moneyDigits is how many digits an amount on an axis has from its first one
	// on, enough for the round steps of an axis, and wholeMoney the amount from
	// which it has no cents.
	moneyDigits = 4
	wholeMoney  = 10
)

// amountTicks are the amounts an axis names: about count, and at least two over
// zero, so that the height of the curve can be read.
func amountTicks(scale chart.Linear, count int) []chart.Tick {
	const least, most = 3, 6
	ticks := scale.Ticks(count)
	for more := count + 1; len(ticks) < least && more <= most; more++ {
		ticks = scale.Ticks(more)
	}
	return ticks
}

// costPlot is what the series draws on the shared axis.
type costPlot struct {
	*costSeries

	// xs is the middle of each request, a fraction of the axis.
	xs         []float32
	sums, bars chart.Linear
	curve      *trendCurve
	// contents are the running sums of the kinds of content, nil for one the
	// series does not have. They share the axis of the curve, their total.
	contents [contentKinds]*trendCurve
}

func newCostPlot(series *costSeries) *costPlot {
	n := len(series.requests)
	p := &costPlot{costSeries: series, xs: make([]float32, n)}
	p.sums = p.scale(series.total)
	p.bars = p.scale(series.at(series.peak).amount)
	ys := make([]float32, n)
	for i, r := range series.requests {
		p.xs[i] = (float32(i) + half) / float32(n)
		ys[i] = p.sums.At(r.sum)
	}
	p.curve = &trendCurve{xs: p.xs, ys: ys, fill: softFill}
	for _, content := range series.contents {
		p.contents[content.kind] = p.contentCurve(content.kind)
	}
	return p
}

// contentCurve is the running sum of a kind of content. That of the compactions,
// which no message caused, is dashed.
func (p *costPlot) contentCurve(kind int) *trendCurve {
	c := &trendCurve{xs: p.xs, ys: make([]float32, len(p.requests))}
	for i, r := range p.requests {
		c.ys[i] = p.sums.At(r.contents[kind])
	}
	if kind == contentCompaction {
		c.dash, c.apart = compactionDash, compactionApart
	}
	return c
}

// scale is an axis from nothing to the highest amount.
func (p *costPlot) scale(highest float64) chart.Linear {
	if highest <= 0 {
		highest = 1
	}
	scale := chart.NewLinear(0, highest*(1+costOver))
	scale.Format = moneyTick
	if !p.priced {
		scale.Format = tokenTick
	}
	return scale
}

// moneyTick writes a round amount: $0, $0.00002, $0.05, $0.125, $1.50, $20.
func moneyTick(v float64) string {
	switch {
	case v == 0:
		return "$0"
	case v >= wholeMoney && v == math.Trunc(v):
		return "$" + strconv.FormatFloat(v, 'f', 0, 64)
	}
	leading := int(math.Floor(math.Log10(v))) + 1
	text := strconv.FormatFloat(v, 'f', max(moneyDigits-leading, len("00")), 64)
	cents := strings.Index(text, ".") + len(".00")
	return "$" + text[:cents] + strings.TrimRight(text[cents:], "0")
}

// place is the request at a fraction of the axis, from 1.
func (p *costPlot) place(f float32) int {
	n := len(p.requests)
	return min(max(int(f*float32(n)), 0), n-1) + 1
}

// step is the place before or after one, or the last while there is none.
func (p *costPlot) step(place, by int) int {
	if !p.holds(place) {
		place = len(p.requests)
	}
	return min(max(place+by, 1), len(p.requests))
}

// shared is how many requests share a bar in a chart of the given width.
func (p *costPlot) shared(width float32) int {
	return max(1, int(math.Ceil(float64(barLeast*float32(len(p.requests))/max(width, 1)))))
}

// column is the stretch of the area r that the bar of a place stands in.
func (p *costPlot) column(r ui.Rect, place int) ui.Rect {
	each, n := p.shared(r.W), len(p.requests)
	first := (place - 1) / each * each
	left, right := chart.X(r, float32(first)/float32(n)), chart.X(r, float32(min(first+each, n))/float32(n))
	wide := min((right-left)*barShare, barMost)
	return ui.Rect{X: (left + right - wide) / 2, Y: r.Y, W: wide, H: r.H}
}

// columns are the places whose bars show: of the requests that share one, the
// highest.
func (p *costPlot) columns(width float32) []int {
	var out []int
	each := p.shared(width)
	for first := 0; first < len(p.requests); first += each {
		best := first + 1
		for place := best; place <= min(first+each, len(p.requests)); place++ {
			if p.at(place).amount > p.at(best).amount {
				best = place
			}
		}
		out = append(out, best)
	}
	return out
}

// labels are the ticks of the shared axis: when requests started, or their
// places while a time is not known.
func (p *costPlot) labels(width float32, zone *time.Location) []chart.Tick {
	n := len(p.requests)
	room := float32(replyRoom)
	if width < trendNarrow {
		room = replyThin
	}
	write := p.axisText(zone)
	var out []chart.Tick
	add := func(i int) {
		if text := write(i); len(out) == 0 || out[len(out)-1].Label != text {
			out = append(out, chart.Tick{At: p.xs[i], Label: text})
		}
	}
	every := replySpacing(width/float32(n), room)
	for i := 0; i < n-1; i += every {
		if i == 0 || (p.xs[n-1]-p.xs[i])*width > endRoom {
			add(i)
		}
	}
	add(n - 1)
	return out
}

// axisText is how the axis writes request i.
func (p *costPlot) axisText(zone *time.Location) func(i int) string {
	at := func(i int) time.Time { return p.requests[i].turn.StartedAt.In(zone) }
	if slices.ContainsFunc(p.requests, func(r costRequest) bool { return r.turn.StartedAt.IsZero() }) {
		return func(i int) string { return strconv.Itoa(i + 1) }
	}
	layout := minuteLayout
	if !sameDay(at(0), at(len(p.requests)-1)) {
		layout = dayLayout
	}
	return func(i int) string { return at(i).Format(layout) }
}
