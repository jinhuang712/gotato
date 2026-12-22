package window

import (
	"slices"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// cacheReply is one reply that used input, a point on both charts of the Cache
// view.
type cacheReply struct {
	turn  timeline.TurnUsage
	kinds [3]cacheKind
	// missed says it read less from the cache than it could, why is the reason,
	// "" when it is not known, and before the hit rate of the reply before it.
	missed bool
	why    string
	before float64
}

// rate is the share of the input the reply read from the cache.
func (r cacheReply) rate() float64 { return r.kinds[kindRead].Share }

// level is the height of a kind's upper edge in the stack, in tokens: not cached
// from zero, then the writes, and the reads up to the whole input.
func (r cacheReply) level(kind int) uint64 {
	sum := uint64(0)
	for _, k := range r.kinds[kind:] {
		sum += k.Tokens
	}
	return sum
}

// cacheSeries is every reply of a conversation that used input, oldest first.
// used says that one of them used the cache, and writes that one reported what
// it wrote to it.
type cacheSeries struct {
	replies      []cacheReply
	used, writes bool
}

func (a *App) cacheSeriesOf(requests []timeline.TurnUsage) *cacheSeries {
	turns := usedTurns(requests)
	missed := misses(requests, turns)
	series := &cacheSeries{}
	for n, i := range turns {
		r := cacheReply{turn: requests[i], kinds: cacheKinds(requests[i].Usage)}
		if slices.Contains(missed, i) {
			r.missed, r.why, r.before = true, a.whyMissed(requests, i), series.replies[n-1].rate()
		}
		series.replies = append(series.replies, r)
		series.writes = series.writes || r.kinds[kindWrite].Tokens > 0
		series.used = series.used || r.kinds[kindRead].Tokens > 0
	}
	series.used = series.used || series.writes
	return series
}

// kinds are the kinds the view shows, in the order of the stack from its top:
// the writes only when a reply reported some.
func (s *cacheSeries) kinds() []int {
	if s.writes {
		return []int{kindRead, kindWrite, kindFresh}
	}
	return []int{kindRead, kindFresh}
}

// cacheShown is what a range holds of a series: its replies, the misses among
// them, and how their input split.
type cacheShown struct {
	*cacheSeries
	replies []cacheReply
	missed  []cacheReply
	input   uint64
	split   [3]cacheKind
}

// within is the last replies of the series, or all of them when last is 0.
func (s *cacheSeries) within(last int) *cacheShown {
	shown := &cacheShown{cacheSeries: s, replies: s.replies}
	if last > 0 {
		shown.replies = s.replies[max(len(s.replies)-last, 0):]
	}
	for _, r := range shown.replies {
		if r.missed {
			shown.missed = append(shown.missed, r)
		}
	}
	total := timeline.Sum(shown.turns())
	shown.input, shown.split = total.InputTokens, cacheKinds(total)
	return shown
}

func (s *cacheShown) turns() []timeline.TurnUsage {
	turns := make([]timeline.TurnUsage, len(s.replies))
	for i, r := range s.replies {
		turns[i] = r.turn
	}
	return turns
}

// rate is all reads of the range over all its input.
func (s *cacheShown) rate() float64 { return s.split[kindRead].Share }

// find is the index in the range of the reply of a number, or -1.
func (s *cacheShown) find(number int) int {
	return slices.IndexFunc(s.replies, func(r cacheReply) bool { return r.turn.Number == number })
}
