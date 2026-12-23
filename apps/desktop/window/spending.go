package window

import (
	"fmt"

	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// turnCost is what one request cost, when its model has rates.
func (u *usage) turnCost(t timeline.TurnUsage) (float64, bool) {
	rates, ok := u.catalog.ratesOf(t)
	if !ok {
		return 0, false
	}
	return timeline.Cost(t.Usage, rates), true
}

// splitOf is what one request cost by kind of token, when its model has rates.
func (u *usage) splitOf(t timeline.TurnUsage) (timeline.CostSplit, bool) {
	rates, ok := u.catalog.ratesOf(t)
	if !ok {
		return timeline.CostSplit{}, false
	}
	return timeline.CostBy(t.Usage, rates), true
}

// spent is what the conversation cost so far. It is known only when every
// request that used tokens has rates.
func (u *usage) spent(turns []timeline.TurnUsage) (float64, bool) {
	total, known := 0.0, false
	for _, t := range turns {
		if t.Usage == (models.Usage{}) {
			continue
		}
		cost, ok := u.turnCost(t)
		if !ok {
			return 0, false
		}
		total, known = total+cost, true
	}
	return total, known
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

// costCells are the cost cell of each request and of the totals, and
// whether the table has a cost column at all: none when no request has
// rates. A total shows only when every request that used tokens has rates.
func (u *usage) costCells(turns []timeline.TurnUsage) (rows [][]string, total []string, priced bool) {
	rows = make([][]string, len(turns))
	for i, t := range turns {
		if v, ok := u.turnCost(t); ok {
			rows[i], priced = []string{money(v)}, true
		}
	}
	if !priced {
		return make([][]string, len(turns)), nil, false
	}
	for i := range rows {
		if rows[i] == nil {
			rows[i] = []string{""}
		}
	}
	total = []string{""}
	if cost, ok := u.spent(turns); ok {
		total = []string{money(cost)}
	}
	return rows, total, true
}
