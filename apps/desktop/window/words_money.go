package window

import (
	"math"
	"strconv"
	"strings"
)

// This file writes amounts in US dollars: what something cost, a value on an
// axis, and a price.

// The amounts a cost is written by. From moneyWhole on it has cents, under it
// moneyPlaces decimals, and under moneyLeast it is less than the least.
const (
	moneyWhole  = 1
	moneyLeast  = 0.001
	moneyPlaces = 3
	centPlaces  = 2
)

// money writes a cost: $1.24, $0.042, or <$0.001.
func money(v float64) string {
	switch {
	case v > 0 && v < moneyLeast:
		return "<$" + decimal(moneyLeast, moneyPlaces)
	case rounded(v, moneyPlaces) >= moneyWhole:
		return "$" + decimal(v, centPlaces)
	}
	return "$" + decimal(v, moneyPlaces)
}

// tickDigits is how many digits an amount on an axis has from its first one on,
// enough for the round steps of an axis, and tickWhole the amount from which a
// whole one has no cents.
const (
	tickDigits = 4
	tickWhole  = 10
)

// moneyTick writes a round amount: $0, $0.00002, $0.05, $0.125, $1.50, $20.
func moneyTick(v float64) string {
	switch {
	case v == 0:
		return "$0"
	case v >= tickWhole && v == math.Trunc(v):
		return "$" + decimal(v, 0)
	}
	leading := int(math.Floor(math.Log10(v))) + 1
	text := decimal(v, max(tickDigits-leading, centPlaces))
	cents := strings.Index(text, ".") + len(".00")
	return "$" + text[:cents] + strings.TrimRight(text[cents:], "0")
}

// centsNear is how near a whole number a price or its cents count as one, which
// a price kept as a float may miss by a little.
const centsNear = 1e-6

// price writes a price: whole dollars bare, cents with two places, and a
// smaller part as it is.
func price(v float64) string {
	whole := func(v float64) bool { return math.Abs(v-math.Round(v)) < centsNear }
	switch {
	case whole(v):
		return "$" + decimal(v, 0)
	case whole(v * percent):
		return "$" + decimal(v, centPlaces)
	}
	return "$" + strconv.FormatFloat(v, 'f', -1, 64)
}
