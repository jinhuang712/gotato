package window

import (
	"fmt"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// spent is what the requests cost.
func (u *usage) spent(turns []timeline.TurnUsage) (float64, bool) { return u.add(turns, timeline.Cost) }

// add adds up an amount of each request that used tokens, worked out from its
// usage and its rates. The sum is known only when some used tokens and the model
// of each has rates.
func (u *usage) add(turns []timeline.TurnUsage, amount func(models.Usage, contract.Rates) float64) (float64, bool) {
	total, known, ratesOf := 0.0, false, u.catalog.ratesOf()
	for _, t := range turns {
		if t.Usage == (models.Usage{}) {
			continue
		}
		rates := ratesOf(t)
		if rates == nil {
			return 0, false
		}
		total, known = total+amount(t.Usage, *rates), true
	}
	return total, known
}

// saving is what the prompt cache saved on some requests, which is known when
// their cost is. It is not above 0 until what was written to the cache was read,
// since writing costs more than plain input.
type saving struct {
	amount float64
	known  bool
}

func (u *usage) saved(turns []timeline.TurnUsage) saving {
	amount, known := u.add(turns, timeline.Saved)
	return saving{amount, known}
}

// words say the saving on the card, and nothing while it is not known.
func (s saving) words() string {
	switch {
	case !s.known:
		return ""
	case s.amount <= 0:
		return "Nothing yet"
	}
	return money(s.amount)
}

// The amounts below which a cost is written with more digits, or as less
// than the smallest it writes.
const (
	moneyCents = 1.0
	moneyTiny  = 0.001
)

// money writes a cost in US dollars: $1.24, $0.042, or <$0.001.
func money(v float64) string {
	switch {
	case v >= moneyCents:
		return fmt.Sprintf("$%.2f", v)
	case v > 0 && v < moneyTiny:
		return "<$0.001"
	default:
		return fmt.Sprintf("$%.3f", v)
	}
}

// costCells are the cost of each request and of all of them, "" for one that is
// not known, and nothing at all when no request has rates: the table then has no
// column of costs. The total is known only when every request that used tokens
// has rates.
func (u *usage) costCells(turns []timeline.TurnUsage) (costs []string, total string, priced bool) {
	costs = make([]string, len(turns))
	ratesOf := u.catalog.ratesOf()
	for i, t := range turns {
		if rates := ratesOf(t); rates != nil {
			costs[i], priced = money(timeline.Cost(t.Usage, *rates)), true
		}
	}
	if !priced {
		return nil, "", false
	}
	if cost, ok := u.spent(turns); ok {
		total = money(cost)
	}
	return costs, total, true
}
