package window

import (
	"cmp"
	"math"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// costStack is the order the Cost view lists and stacks the kinds of token in.
var costStack = []tokenKind{tokenHit, tokenFresh, tokenWrite, tokenOutput}

// costRequest is one request that used tokens: a reply's or a compaction's.
type costRequest struct {
	turn timeline.TurnUsage
	// after is when the reply before it started, zero when that is not known.
	after  time.Time
	tokens tokenCounts
	// amounts are what each kind of token comes to, amount is their sum, and
	// sum that of all requests up to this one, in the unit of the series.
	amounts     [tokenKinds]float64
	amount, sum float64
	// contents are what each kind of content comes to in all requests up to
	// this one. They add up to sum.
	contents [contentKinds]float64
	// cost is the price of the request and costs that of each kind of token, and
	// priced says that they are known.
	cost   float64
	costs  [tokenKinds]float64
	priced bool
}

// costSeries is every request of a conversation that used tokens, oldest first,
// and how they split. Its amounts are US dollars, or tokens while the price of a
// request is not known.
type costSeries struct {
	requests []costRequest
	priced   bool
	// unpriced are the models with no rates.
	unpriced []string
	total    float64
	tokens   tokenCounts
	amounts  [tokenKinds]float64
	split    costSplit
	contents []costContent
	saved    saving
	// peak is the place of the request with the highest amount, from 1.
	peak int
}

func (u *usage) costSeriesOf(ledger []timeline.TurnUsage) *costSeries {
	series := &costSeries{priced: true, saved: u.saved(ledger)}
	var after time.Time
	for _, t := range ledger {
		if t.Usage != (models.Usage{}) {
			series.requests = append(series.requests, costRequest{turn: t, after: after, tokens: tokensOf(t.Usage)})
		}
		if !t.IsCompaction() {
			after = t.StartedAt
		}
	}
	u.priceRequests(series)
	series.addUp()
	return series
}

// priceRequests prices the requests whose model has rates, and names the models
// that have none.
func (u *usage) priceRequests(series *costSeries) {
	ratesOf := u.catalog.ratesOf()
	for i := range series.requests {
		r := &series.requests[i]
		rates := ratesOf(r.turn)
		if rates == nil {
			series.priced = false
			if !slices.Contains(series.unpriced, r.turn.ModelID()) {
				series.unpriced = append(series.unpriced, r.turn.ModelID())
			}
			continue
		}
		r.cost, r.priced = timeline.Cost(r.turn.Usage, *rates), true
		split := timeline.CostBy(r.turn.Usage, *rates)
		r.costs = [tokenKinds]float64{tokenHit: split.Read, tokenWrite: split.Written, tokenFresh: split.Fresh, tokenOutput: split.Output}
	}
}

// addUp gives every request its amount and its running sum, and the series its
// totals.
func (s *costSeries) addUp() {
	for i := range s.requests {
		r := &s.requests[i]
		r.amount, r.amounts = r.cost, r.costs
		if !s.priced {
			r.amount = float64(r.tokens.input() + r.tokens[tokenOutput])
			for kind, n := range r.tokens {
				r.amounts[kind] = float64(n)
			}
		}
		s.total += r.amount
		r.sum = s.total
		for kind := range tokenKinds {
			s.tokens[kind] += r.tokens[kind]
			s.amounts[kind] += r.amounts[kind]
		}
		if s.peak == 0 || r.amount > s.requests[s.peak-1].amount {
			s.peak = i + 1
		}
		s.split.add(r)
		r.contents = s.split.contents
	}
	s.contents = s.split.rows()
}

// contentOrder is the kinds of content a series has, from 1, the highest first,
// and then 0.
type contentOrder [contentKinds]int

func (s *costSeries) order() contentOrder {
	var order contentOrder
	for i, c := range s.contents {
		order[i] = c.kind + 1
	}
	return order
}

// kinds are the kinds of content of an order.
func (o contentOrder) kinds() []int {
	var out []int
	for _, kind := range o {
		if kind > 0 {
			out = append(out, kind-1)
		}
	}
	return out
}

// kinds are the kinds the view shows: the writes only when a request reported
// some.
func (s *costSeries) kinds() []tokenKind {
	if s.tokens[tokenWrite] > 0 {
		return costStack
	}
	return []tokenKind{tokenHit, tokenFresh, tokenOutput}
}

// holds reports whether the series has a request at a place, from 1.
func (s *costSeries) holds(place int) bool { return place >= 1 && place <= len(s.requests) }

// at is the request at a place, or none.
func (s *costSeries) at(place int) costRequest {
	if !s.holds(place) {
		return costRequest{}
	}
	return s.requests[place-1]
}

// newestFirst is the places of the requests with the newest first.
func (s *costSeries) newestFirst() []int {
	places := make([]int, len(s.requests))
	for i := range places {
		places[i] = len(places) - i
	}
	return places
}

// highestFirst is the places of the requests with the highest amount first, and
// the newest first among equals.
func (s *costSeries) highestFirst() []int {
	places := s.newestFirst()
	slices.SortStableFunc(places, func(x, y int) int { return cmp.Compare(s.at(y).amount, s.at(x).amount) })
	return places
}

// text writes an amount in the unit of the series.
func (s *costSeries) text(amount float64) string {
	if s.priced {
		return money(amount)
	}
	return grouped(int(math.Round(amount)))
}

// share is the part of the total an amount is, between 0 and 1.
func (s *costSeries) share(amount float64) float64 {
	if s.total == 0 {
		return 0
	}
	return amount / s.total
}

// sameDay reports whether the first and the last request are of one day.
func (s *costSeries) sameDay(zone *time.Location) bool {
	n := len(s.requests)
	return n == 0 || sameDay(s.requests[0].turn.StartedAt.In(zone), s.requests[n-1].turn.StartedAt.In(zone))
}

// clock writes when a request started, with the day when the conversation has
// requests of more than one.
func (s *costSeries) clock(r costRequest, zone *time.Location) string {
	return clockWithin(r.turn.StartedAt, s.requests[0].turn.StartedAt, s.requests[len(s.requests)-1].turn.StartedAt, zone)
}
