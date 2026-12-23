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
		if _, ok := a.catalog.ratesOf(timeline.TurnUsage{Asked: model}); ok != want {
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

// The line under the Context view's title speaks only when the last request
// read less from the cache than the request before it had cached, so the
// provider wrote the prompt again; a conversation that grows and reads its
// cache as expected says nothing.
func TestReuseLine(t *testing.T) {
	used := func(input, read, write uint64) timeline.TurnUsage {
		return timeline.TurnUsage{Usage: models.Usage{InputTokens: input, CacheReadTokens: read, CacheWriteTokens: write}}
	}
	first, grown := used(1000, 0, 1000), used(1200, 1000, 200)
	for _, c := range []struct {
		name  string
		turns []timeline.TurnUsage
		want  string
	}{
		{"one request", []timeline.TurnUsage{first}, ""},
		{"read as expected", []timeline.TurnUsage{first, grown, used(1400, 1200, 200)}, ""},
		{"no cache reported", []timeline.TurnUsage{used(1000, 0, 0), used(1200, 0, 0)}, ""},
		{"a request in flight", []timeline.TurnUsage{first, grown, {}}, ""},
		{"read nothing", []timeline.TurnUsage{first, grown, used(1400, 0, 1400)}, "The last request could not reuse the cache"},
		{"read a part", []timeline.TurnUsage{first, grown, used(1400, 300, 1100)}, "The last request reused only part of the cache"},
	} {
		if got := reuseLine(c.turns); got != c.want {
			t.Errorf("%s: reuseLine = %q, want %q", c.name, got, c.want)
		}
	}
}
