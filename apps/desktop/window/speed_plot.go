package window

import (
	"math"
	"slices"
	"sort"
	"time"

	"github.com/egoist/mygo/ui/chart"
)

// speedPickKind says what a cursor of the Speed view is on.
type speedPickKind int

const (
	pickNothing speedPickKind = iota
	pickReply
	pickGap
)

// speedPick is a reply or a compaction gap, by its index in the series.
type speedPick struct {
	kind  speedPickKind
	index int
}

// The shape of the vertical axes: the room over and under the curve as shares
// of its height, and about how many values an axis names.
const (
	speedOver  = 0.15
	speedUnder = 0.6
	speedTicks = 4
	// gapReach is how far from the middle between two replies, as a share of
	// the way between them, the pointer is on the gap in place of a reply.
	gapReach = 0.24
)

// speedPlot is what a window of the series draws on the shared axis.
type speedPlot struct {
	*speedShown
	byTime bool
	// xs is where each reply of the window stands, a fraction of the axis.
	xs    []float32
	scale [speedMetrics]chart.Linear
	curve [speedMetrics]*trendCurve
}

// newSpeedPlot spaces the replies evenly, or by the time they started.
func newSpeedPlot(shown *speedShown, axis int) *speedPlot {
	plot := &speedPlot{speedShown: shown, byTime: axis == axisTime && shown.timed}
	replies := shown.replies()
	plot.xs = make([]float32, len(replies))
	for i, r := range replies {
		plot.xs[i] = plot.reply(i)
		if plot.byTime {
			plot.xs[i] = plot.time(r.at)
		}
	}
	for m := range speedMetrics {
		plot.scale[m] = speedScale(replies, m)
		plot.curve[m] = plot.trend(m)
	}
	return plot
}

// reply is where reply i of the window stands when they are spaced evenly.
func (p *speedPlot) reply(i int) float32 {
	return chart.NewLinear(0, float64(len(p.xs)-1)).At(float64(i))
}

func (p *speedPlot) time(t time.Time) float32 { return chart.NewTime(p.from, p.to).At(t) }

// speedScale fits the vertical axis of a measure to the replies in the window.
func speedScale(replies []speedSample, m speedMetric) chart.Linear {
	var known []float64
	for _, r := range replies {
		if !math.IsNaN(r.value[m]) {
			known = append(known, r.value[m])
		}
	}
	lo, hi := chart.Extent(known...)
	height := hi - lo
	if height == 0 {
		height = hi / 2
	}
	scale := chart.NewLinear(max(0, lo-speedUnder*height), hi+speedOver*height)
	if scale.Hi >= 10*thousand {
		scale.Format = func(v float64) string { return thousands(int(v)) }
	}
	return scale
}

// trend is the curve of a measure. A compaction gap breaks it over its real
// width by time, and with a slit by reply.
func (p *speedPlot) trend(m speedMetric) *trendCurve {
	c := &trendCurve{}
	for i, r := range p.replies() {
		if r.gap >= 0 && i > 0 {
			if p.byTime {
				c.xs, c.ys = append(c.xs, p.xs[i]), append(c.ys, float32(math.NaN()))
			} else {
				c.slits = append(c.slits, i)
			}
		}
		y := float32(math.NaN())
		if v := r.value[m]; !math.IsNaN(v) {
			y = p.scale[m].At(v)
		}
		c.xs, c.ys = append(c.xs, p.xs[i]), append(c.ys, y)
	}
	return c
}

// span is the stretch of the axis a gap takes: its time inside the window, or
// the room between the replies beside it. At an end of the window it takes half
// a reply's room.
func (p *speedPlot) span(gap int) (from, to float32) {
	g := p.gaps[gap]
	if p.byTime {
		return p.time(p.clamped(g.start)), p.time(p.clamped(g.end))
	}
	half := float32(1)
	if len(p.xs) > 1 {
		half = p.xs[1] / 2
	}
	switch i := g.after - p.first; {
	case i <= 0:
		return 0, half
	case i >= len(p.xs):
		return 1 - half, 1
	default:
		return p.xs[i-1], p.xs[i]
	}
}

// holds reports whether the window shows what a pick is on.
func (p *speedPlot) holds(pick speedPick) bool {
	switch pick.kind {
	case pickReply:
		return pick.index >= p.first && pick.index < p.past
	case pickGap:
		return pick.index >= p.gapFirst && pick.index < p.gapPast
	}
	return false
}

// latest is the last reply of the window.
func (p *speedPlot) latest() speedPick {
	if len(p.xs) == 0 {
		return speedPick{}
	}
	return speedPick{pickReply, p.past - 1}
}

// at is what the axis has at the fraction f: a gap, or the nearest reply.
func (p *speedPlot) at(f float32) speedPick {
	if len(p.xs) == 0 {
		return speedPick{}
	}
	f = min(max(f, 0), 1)
	if gap := p.gapAt(f); gap >= 0 {
		return speedPick{pickGap, gap}
	}
	return speedPick{pickReply, p.first + chart.Nearest(p.xs, f)}
}

// gapAt is the index of the gap at f, or -1.
func (p *speedPlot) gapAt(f float32) int {
	if p.byTime {
		t := p.timeRange.at(f)
		in := slices.IndexFunc(p.pauses(), func(g speedGap) bool { return !t.Before(g.start) && t.Before(g.end) })
		if in < 0 {
			return -1
		}
		return p.gapFirst + in
	}
	i := sort.Search(len(p.xs), func(i int) bool { return p.xs[i] >= f })
	if i == 0 || i == len(p.xs) || p.replies()[i].gap < 0 {
		return -1
	}
	middle := (f - p.xs[i-1]) / (p.xs[i] - p.xs[i-1])
	if math.Abs(float64(middle)-0.5) >= gapReach {
		return -1
	}
	return p.replies()[i].gap
}

// step is the reply before or after a pick, and from a gap the one beside it.
func (p *speedPlot) step(pick speedPick, by int) speedPick {
	i := pick.index + by
	if pick.kind == pickGap {
		i = p.gaps[pick.index].after
		if by < 0 {
			i--
		}
	}
	return speedPick{pickReply, min(max(i, p.first), p.past-1)}
}
