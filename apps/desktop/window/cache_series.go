package window

import (
	"slices"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// cacheReply is one reply that used input, a point on both charts of the Cache
// view.
type cacheReply struct {
	turn   timeline.TurnUsage
	tokens tokenCounts
	// at is the index of its request in the ledger.
	at int
	// missed says it read less from the cache than it could, why is the reason,
	// and before the hit rate of the reply before it.
	missed bool
	why    missWhy
	before float64
}

// rate is the share of the input the reply read from the cache.
func (r cacheReply) rate() float64 { return r.tokens.share(tokenHit) }

// level is the height of a kind's upper edge in the stack, in tokens: not cached
// from zero, then the writes, and the reads up to the whole input.
func (r cacheReply) level(kind tokenKind) uint64 {
	sum := uint64(0)
	for _, tokens := range r.tokens[kind:inputKinds] {
		sum += tokens
	}
	return sum
}

// cacheSeries is the ledger of a conversation and every reply of it that used
// input, oldest first. used says that a request used the cache, and writes that
// one reported what it wrote to it.
type cacheSeries struct {
	requests     []timeline.TurnUsage
	replies      []cacheReply
	used, writes bool
}

func (u *usage) cacheSeriesOf(requests []timeline.TurnUsage) *cacheSeries {
	turns := usedTurns(requests)
	total := timeline.Sum(requests)
	series := &cacheSeries{requests: requests, writes: total.CacheWriteTokens > 0, used: tokensOf(total).cached()}
	for n, i := range turns {
		r := cacheReply{turn: requests[i], tokens: tokensOf(requests[i].Usage), at: i}
		if n > 0 {
			before := series.replies[n-1]
			if missed(before.turn.Usage, r.turn.Usage) {
				r.missed, r.why, r.before = true, u.whyMissed(requests, before.at, i), before.rate()
			}
		}
		series.replies = append(series.replies, r)
	}
	return series
}

// curve is how the input of the last replies split, oldest first, and nothing
// while no request used the cache.
func (s *cacheSeries) curve() []tokenCounts {
	if !s.used {
		return nil
	}
	var out []tokenCounts
	for _, r := range s.replies[max(len(s.replies)-curveTurns, 0):] {
		out = append(out, r.tokens)
	}
	return out
}

// kinds are the kinds the view shows, in the order of the stack from its top:
// the writes only when a request reported some.
func (s *cacheSeries) kinds() []tokenKind {
	if s.writes {
		return []tokenKind{tokenHit, tokenWrite, tokenFresh}
	}
	return []tokenKind{tokenHit, tokenFresh}
}

// cacheShown is what a range holds of a series: its replies, the misses among
// them, and its requests with the tokens they used. The requests are those from
// its first reply on, or all, and count the compactions the charts leave out.
type cacheShown struct {
	*cacheSeries

	requests []timeline.TurnUsage
	replies  []cacheReply
	missed   []cacheReply
	tokens   tokenCounts
}

// within is the last replies of the series, or all of them when last is 0.
func (s *cacheSeries) within(last int) *cacheShown {
	shown := &cacheShown{cacheSeries: s, requests: s.requests, replies: s.replies}
	if past := len(s.replies) - last; last > 0 && past > 0 {
		shown.replies = s.replies[past:]
		shown.requests = s.requests[shown.replies[0].at:]
	}
	for _, r := range shown.replies {
		if r.missed {
			shown.missed = append(shown.missed, r)
		}
	}
	shown.tokens = tokensOf(timeline.Sum(shown.requests))
	return shown
}

// rate is all reads of the range over all its input.
func (s *cacheShown) rate() float64 { return s.tokens.share(tokenHit) }

// find is the index in the range of the reply of a number, or -1.
func (s *cacheShown) find(number int) int {
	return slices.IndexFunc(s.replies, func(r cacheReply) bool { return r.turn.Number == number })
}
