package window

import (
	"math"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// speedMetric is one of the two measures the Speed view draws.
type speedMetric int

// The measures, in the order of their charts: the output speed in tokens a
// second, and the time to the first token in seconds.
const (
	speedRate speedMetric = iota
	speedDelay
	speedMetrics
)

// speedValues holds one number for each measure, NaN while it is not known.
type speedValues [speedMetrics]float64

// speedSample is one reply that ended, a point on both charts.
type speedSample struct {
	turn timeline.TurnUsage
	// at is when its request started and end is when the reply ended.
	at, end time.Time
	value   speedValues
	// gap is the index of the compaction gap before the reply, or -1.
	gap int
}

// speedGap is the time between two replies with a compaction between them.
// after is the index of the reply that follows it.
type speedGap struct {
	start, end time.Time
	after      int
}

// speedSeries is every reply of a conversation that ended, oldest first, and
// the compaction gaps between them. timed says that they stand on a time axis.
type speedSeries struct {
	samples []speedSample
	gaps    []speedGap
	timed   bool
}

// speedSeriesOf reads the ledger. A compaction shows as a request of its own or
// as a mark on the Turn after it, which may itself have given no reply.
func speedSeriesOf(requests []timeline.TurnUsage) *speedSeries {
	series := &speedSeries{timed: true}
	compacted := false
	for _, t := range requests {
		compacted = compacted || compacts(t)
		if t.IsCompaction() || !replied(t) {
			continue
		}
		t.Compacted = compacted
		series.add(t)
		compacted = false
	}
	return series
}

// replied reports whether a Turn has a reply that ended.
func replied(t timeline.TurnUsage) bool { return t.ReplyElapsed > 0 || t.Usage.OutputTokens > 0 }

// add adds a reply, with a gap before it when a compaction came since the last.
func (s *speedSeries) add(t timeline.TurnUsage) {
	sample := speedSample{turn: t, at: t.StartedAt, end: t.StartedAt.Add(t.ReplyElapsed), value: speedValuesOf(t), gap: -1}
	n := len(s.samples)
	// [CONTRACT] an axis needs times in order, and a change of the clock can run them back.
	s.timed = s.timed && !t.StartedAt.IsZero() && (n == 0 || !sample.at.Before(s.samples[n-1].end))
	if t.Compacted && n > 0 {
		sample.gap = len(s.gaps)
		s.gaps = append(s.gaps, speedGap{s.samples[n-1].end, sample.at, n})
	}
	s.samples = append(s.samples, sample)
}

func speedValuesOf(t timeline.TurnUsage) speedValues {
	value := speedValues{math.NaN(), math.NaN()}
	if rate, ok := timeline.Speed(t); ok {
		value[speedRate] = rate
	}
	if t.FirstToken > 0 {
		value[speedDelay] = t.FirstToken.Seconds()
	}
	return value
}

// curve is the last replies whose speed is known, oldest first.
func (s *speedSeries) curve() []speedPoint {
	var points []speedPoint
	for _, r := range slices.Backward(s.samples) {
		if math.IsNaN(r.value[speedRate]) {
			continue
		}
		points = append(points, speedPoint{r.turn.Number, r.value[speedRate], r.turn.FirstToken, r.turn.Usage.OutputTokens})
		if len(points) == speedCurveCap {
			break
		}
	}
	slices.Reverse(points)
	return points
}

// firstToken is the time to the first token of the last reply it is known of,
// or 0.
func (s *speedSeries) firstToken() time.Duration {
	for _, r := range slices.Backward(s.samples) {
		if r.turn.FirstToken > 0 {
			return r.turn.FirstToken
		}
	}
	return 0
}

// session is the time from the first request to the end of the last reply.
func (s *speedSeries) session() timeRange {
	if len(s.samples) == 0 {
		return timeRange{}
	}
	return timeRange{s.samples[0].at, s.samples[len(s.samples)-1].end}
}

// speedFigures sums up the replies of a window. The average speed is all output
// over all generation time, and the average first token and both medians give
// each reply one weight.
type speedFigures struct {
	average, median speedValues
	peak            float64
	output          uint64
	// paused is the time of the compaction gaps inside the window.
	paused time.Duration
}

func speedFiguresOf(replies []speedSample) speedFigures {
	turns := make([]timeline.TurnUsage, len(replies))
	var known [speedMetrics][]float64
	f := speedFigures{peak: math.NaN()}
	for i, r := range replies {
		turns[i] = r.turn
		f.output += r.turn.Usage.OutputTokens
		for m, v := range r.value {
			if !math.IsNaN(v) {
				known[m] = append(known[m], v)
			}
		}
	}
	f.average = speedValues{math.NaN(), meanOf(known[speedDelay])}
	if rate, ok := timeline.AverageSpeed(turns); ok {
		f.average[speedRate], f.peak = rate, slices.Max(known[speedRate])
	}
	f.median = speedValues{medianOf(known[speedRate]), medianOf(known[speedDelay])}
	return f
}

// meanOf is the arithmetic mean of values, NaN of none.
func meanOf(values []float64) float64 {
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

// medianOf is the middle of values, or the mean of the two in the middle, and
// NaN of none.
func medianOf(values []float64) float64 {
	if len(values) == 0 {
		return math.NaN()
	}
	sorted := slices.Sorted(slices.Values(values))
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / 2
}
