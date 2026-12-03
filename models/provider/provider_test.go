package provider

import (
	"testing"

	"github.com/jinhuang712/gotato/models/catalog"
)

// A model's price tier is the smallest prompt size the catalog prices higher,
// and none when it prices every size alike.
func TestThePriceTierIsTheFirstHigherRate(t *testing.T) {
	for _, c := range []struct {
		rates *catalog.Rates
		want  int
	}{
		{nil, 0},
		{&catalog.Rates{Input: 1}, 0},
		{&catalog.Rates{Input: 1, Tiers: []catalog.RateTier{{AboveTokens: 272_000}, {AboveTokens: 100_000}}}, 100_000},
	} {
		var f Found
		f.Rates = c.rates
		if got := f.Describe("").Facts.PriceTierTokens; got != c.want {
			t.Errorf("%+v: price tier = %d, want %d", c.rates, got, c.want)
		}
	}
}

// A model's effort is one it takes, else high, else its least, else none.
func TestEffortsAreTheModelsOwn(t *testing.T) {
	for _, c := range []struct {
		efforts []string
		asked   string
		want    string
	}{
		{[]string{"low", "high"}, "low", "low"},
		{[]string{"low", "high"}, "xhigh", "high"},
		{[]string{"low", "medium"}, "", "low"},
		{nil, "high", ""},
	} {
		var f Found
		f.Efforts = c.efforts
		if got := f.EffortOr(c.asked); got != c.want {
			t.Errorf("%v asked %q = %q, want %q", c.efforts, c.asked, got, c.want)
		}
	}
}
