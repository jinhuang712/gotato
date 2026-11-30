package window

import (
	"testing"

	"github.com/jinhuang712/gotato/gotato"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
)

func TestMoneyAndShare(t *testing.T) {
	for v, want := range map[float64]string{12.345: "$12.35", 0.0424: "$0.042", 0.0004: "<$0.001", 0: "$0.000"} {
		if got := money(v); got != want {
			t.Errorf("money(%v) = %q, want %q", v, got, want)
		}
	}
	for v, want := range map[float64]string{0: "0%", 0.004: "<1%", 0.42: "42%", 1: "100%"} {
		if got := shareText(v); got != want {
			t.Errorf("shareText(%v) = %q, want %q", v, got, want)
		}
	}
}

// A model's rates are found by its ID, or by the ID its dated name starts
// with; a model with none has no cost.
func TestRatesOf(t *testing.T) {
	a := sampleApp()
	a.catalog.Models[2].Rates = &sonnetRates
	for model, want := range map[string]bool{pricedModel: true, pricedModel + "-20261101": true, "claude-opus-5-5": false, "": false} {
		if _, ok := a.ratesOf(model); ok != want {
			t.Errorf("ratesOf(%q) found %v, want %v", model, ok, want)
		}
	}
	turns := []timeline.TurnUsage{
		{Model: pricedModel, Usage: gotato.Usage{InputTokens: 10, OutputTokens: 1}},
		{Model: "claude-opus-5-5", Usage: gotato.Usage{InputTokens: 10}},
	}
	if _, ok := a.spent(turns); ok {
		t.Error("a conversation with a request that has no rates has a cost")
	}
	if _, ok := a.spent(turns[:1]); !ok {
		t.Error("a conversation whose requests all have rates has no cost")
	}
}

func TestContextLines(t *testing.T) {
	if got := cacheLine(gotato.Usage{}); got != "" {
		t.Errorf("cacheLine of nothing = %q", got)
	}
	if got := cacheLine(gotato.Usage{InputTokens: 4, CacheReadTokens: 3}); got != "75% of the input read from the cache" {
		t.Errorf("cacheLine = %q", got)
	}
	stable := timeline.Context{PrefixStable: true}
	if prefixLine(stable, 1) != "" || prefixLine(stable, 2) != "Prompt cache: prefix unchanged" ||
		prefixLine(timeline.Context{}, 2) != "Prompt cache: prefix changed" {
		t.Error("prefixLine says the wrong thing")
	}
}
