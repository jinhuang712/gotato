package window

import (
	"testing"

	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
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

// A model's rates are found by its whole ID, or by its name alone where the
// Session does not name the provider, and never by a name that only begins like
// it; a model with none has no cost.
func TestRatesOf(t *testing.T) {
	a := sampleApp()
	setCatalogModels(a, func(models []contract.ModelInfo) []contract.ModelInfo {
		models[2].Rates = &sonnetRates
		return models
	})
	for model, want := range map[string]bool{"anthropic/" + pricedModel: true, pricedModel: true, pricedModel + "-20261101": false, "claude-opus-5-5": false, "": false} {
		if ok := a.catalog.ratesOf()(timeline.TurnUsage{Asked: model}) != nil; ok != want {
			t.Errorf("ratesOf(%q) found %v, want %v", model, ok, want)
		}
	}
	turns := []timeline.TurnUsage{
		{Model: pricedModel, Usage: models.Usage{InputTokens: 10, OutputTokens: 1}},
		{Model: "claude-opus-5-5", Usage: models.Usage{InputTokens: 10}},
	}
	if _, ok := a.usage.spent(turns); ok {
		t.Error("a conversation with a request that has no rates has a cost")
	}
	if _, ok := a.usage.spent(turns[:1]); !ok {
		t.Error("a conversation whose requests all have rates has no cost")
	}
}

func TestContextLines(t *testing.T) {
	if got := cacheLine(models.Usage{}); got != "" {
		t.Errorf("cacheLine of nothing = %q", got)
	}
	if got := cacheLine(models.Usage{InputTokens: 4, CacheReadTokens: 3}); got != "75% of the input read from the cache" {
		t.Errorf("cacheLine = %q", got)
	}
}

// The line over the ledger says that the last request missed the cache when the
// Cache view says so, and nothing while a conversation reads its cache as
// expected.
func TestReuseLine(t *testing.T) {
	turn := func(number int, input, read, write uint64) timeline.TurnUsage {
		return cachedTurn(turnSpec{number: number, model: "p/alpha", input: input, read: read, write: write})
	}
	a := costApp()
	first, grown := turn(1, 1000, 0, 1000), turn(2, 1200, 1000, 200)
	compaction := turn(0, 1300, 0, 0)
	for _, c := range []struct {
		name     string
		requests []timeline.TurnUsage
		want     string
	}{
		{"one request", []timeline.TurnUsage{first}, ""},
		{"read as expected", []timeline.TurnUsage{first, grown, turn(3, 1400, 1200, 200)}, ""},
		{"no cache reported", []timeline.TurnUsage{turn(1, 1000, 0, 0), turn(2, 1200, 0, 0)}, ""},
		{"a request in flight", []timeline.TurnUsage{first, grown, {Number: 3}}, ""},
		{"a compaction's request is not the last", []timeline.TurnUsage{first, grown, compaction}, ""},
		{"read nothing", []timeline.TurnUsage{first, grown, turn(3, 1400, 0, 1400)}, "The last request could not reuse the cache"},
		{"read a part", []timeline.TurnUsage{first, grown, turn(3, 1400, 300, 1100)}, "The last request reused only part of the cache"},
		{"went back, and read most of a shorter request", []timeline.TurnUsage{turn(1, 10_000, 0, 10_000), turn(2, 6_000, 5_900, 100)}, ""},
	} {
		if got := reuseLine(a.usage.cacheSeriesOf(c.requests)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
