package catalog

import "github.com/jinhuang712/gotato/models"

// tokensPerPrice is the count of tokens that Prices are stated for.
const tokensPerPrice = 1e6

// Prices are what tokens cost, in US dollars per million: input sent fresh,
// input read from the prompt cache, input written to it, and output.
type Prices struct {
	Input      float64 `json:"input"`
	CacheRead  float64 `json:"cache_read"`
	CacheWrite float64 `json:"cache_write"`
	Output     float64 `json:"output"`
}

// Rates are the prices of a model. A request whose prompt is larger than a
// tier's AboveTokens is priced at that tier's prices.
type Rates struct {
	Prices

	Tiers []RateTier `json:"tiers,omitempty"`
}

// RateTier is the prices of a request whose prompt is larger than
// AboveTokens.
type RateTier struct {
	Prices

	AboveTokens int `json:"above_tokens"`
}

// At is the prices of a request whose prompt holds prompt tokens: those of
// the largest tier the prompt is larger than, else the model's own.
func (r Rates) At(prompt uint64) Prices {
	prices, above := r.Prices, 0
	for _, t := range r.Tiers {
		if prompt > uint64(max(t.AboveTokens, 0)) && t.AboveTokens >= above {
			prices, above = t.Prices, t.AboveTokens
		}
	}
	return prices
}

// Cost is what one request that used u costs, in US dollars, at the prices its
// prompt size falls in. The input sent fresh is the input less what was read
// from or written to the prompt cache.
func (r Rates) Cost(u models.Usage) float64 {
	prices := r.At(u.InputTokens)
	cached := min(u.InputTokens, u.CacheReadTokens+u.CacheWriteTokens)
	return (float64(u.InputTokens-cached)*prices.Input +
		float64(u.CacheReadTokens)*prices.CacheRead +
		float64(u.CacheWriteTokens)*prices.CacheWrite +
		float64(u.OutputTokens)*prices.Output) / tokensPerPrice
}
