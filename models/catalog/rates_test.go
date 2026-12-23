package catalog

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// A request is priced by kind of token, at the tier its prompt falls in: the
// largest one the prompt is larger than, in whatever order the tiers stand.
func TestCostTakesTheTierOfThePrompt(t *testing.T) {
	rates := Rates{Input: 1, CacheRead: 0.1, CacheWrite: 1.25, Output: 5, Tiers: []RateTier{
		{AboveTokens: 2000, Input: 100, Output: 500},
		{AboveTokens: 1000, Input: 10, CacheRead: 1, Output: 50},
	}}
	for _, tc := range []struct {
		name  string
		usage models.Usage
		want  float64 // in millionths of a dollar
	}{
		{"every kind", models.Usage{InputTokens: 1000, CacheReadTokens: 600, CacheWriteTokens: 300, OutputTokens: 10}, 100 + 60 + 375 + 50},
		{"past the first tier", models.Usage{InputTokens: 1001, CacheReadTokens: 1000, OutputTokens: 1}, 10 + 1000 + 50},
		{"past both tiers", models.Usage{InputTokens: 2001}, 200_100},
		{"more cached than read in all", models.Usage{InputTokens: 100, CacheReadTokens: 200}, 20},
	} {
		if got := rates.Cost(tc.usage) * tokensPerPrice; math.Abs(got-tc.want) > 1e-6 {
			t.Errorf("%s: cost = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// The prices of a model and of its tiers are flat in JSON, beside their own
// fields.
func TestRatesAreFlatInJSON(t *testing.T) {
	rates := Rates{Input: 1, Output: 5, Tiers: []RateTier{{AboveTokens: 1000, Input: 2, Output: 6}}}
	raw, err := json.Marshal(rates)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"input":1,"cache_read":0,"cache_write":0,"output":5,` +
		`"tiers":[{"input":2,"cache_read":0,"cache_write":0,"output":6,"above_tokens":1000}]}`
	if string(raw) != want {
		t.Errorf("rates = %s, want %s", raw, want)
	}
}
