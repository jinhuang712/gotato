package timeline

import (
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
)

// Sum adds up the usage of turns.
func Sum(turns []TurnUsage) models.Usage {
	var total models.Usage
	for _, t := range turns {
		total = total.Add(t.Usage)
	}
	return total
}

// DecodeDuration returns the reply time after the first token when known,
// or the full reply time when only that can be used.
func DecodeDuration(t TurnUsage) time.Duration {
	if t.FirstToken > 0 && t.ReplyElapsed > t.FirstToken {
		return t.ReplyElapsed - t.FirstToken
	}
	return max(t.ReplyElapsed, 0)
}

// Speed returns output tokens per second when both output and timing are known.
func Speed(t TurnUsage) (float64, bool) {
	if d := DecodeDuration(t); t.Usage.OutputTokens > 0 && d > 0 {
		return float64(t.Usage.OutputTokens) / d.Seconds(), true
	}
	return 0, false
}

// AverageSpeed returns output tokens per second over requests with known speeds.
func AverageSpeed(turns []TurnUsage) (float64, bool) {
	var totalOut uint64
	var totalDur time.Duration
	for _, t := range turns {
		if d := DecodeDuration(t); t.Usage.OutputTokens > 0 && d > 0 {
			totalOut += t.Usage.OutputTokens
			totalDur += d
		}
	}
	if totalDur > 0 {
		return float64(totalOut) / totalDur.Seconds(), true
	}
	return 0, false
}

// CacheRate is the share of the prompt tokens of u read from the prompt
// cache, between 0 and 1. The model bridge counts the cached tokens, read and
// written, inside InputTokens (model/anthropic_stream.go adds them), so the
// share is CacheReadTokens over InputTokens.
func CacheRate(u models.Usage) float64 {
	if u.InputTokens == 0 {
		return 0
	}
	return float64(u.CacheReadTokens) / float64(u.InputTokens)
}

// CostSplit is what a usage costs by kind of token, in US dollars.
type CostSplit struct {
	// Output is the output tokens.
	Output float64
	// Input is the input sent fresh and the input written to the cache.
	Input float64
	// Cached is the input read from the cache.
	Cached float64
}

// Total is the whole cost.
func (c CostSplit) Total() float64 { return c.Output + c.Input + c.Cached }

// CatalogRates is r as the type of the catalog, which knows how a request is
// priced. The contract carries its own type, since it imports nothing of this
// repository.
func CatalogRates(r contract.Rates) catalog.Rates {
	out := catalog.Rates{Prices: catalog.Prices(r.Prices)}
	for _, t := range r.Tiers {
		out.Tiers = append(out.Tiers, catalog.RateTier{AboveTokens: t.AboveTokens, Prices: catalog.Prices(t.Prices)})
	}
	return out
}

// Cost is what one request that used u costs at rates, in US dollars.
func Cost(u models.Usage, rates contract.Rates) float64 { return CatalogRates(rates).Cost(u) }

// CostBy splits what u costs at rates (Cost) by kind of token.
func CostBy(u models.Usage, rates contract.Rates) CostSplit {
	atSize := catalog.Rates{Prices: CatalogRates(rates).At(u.InputTokens)}
	read, written := u.CacheReadTokens, u.CacheWriteTokens
	return CostSplit{
		Output: atSize.Cost(models.Usage{OutputTokens: u.OutputTokens}),
		Input:  atSize.Cost(models.Usage{InputTokens: max(u.InputTokens, read+written) - read, CacheWriteTokens: written}),
		Cached: atSize.Cost(models.Usage{InputTokens: read, CacheReadTokens: read}),
	}
}

// Saved is what the prompt cache saved on u at rates: what u would have cost
// with every input token sent fresh, less what it cost. It is below 0 while
// what was written to the cache has not been read, as writing costs more than
// plain input.
func Saved(u models.Usage, rates contract.Rates) float64 {
	fresh := models.Usage{InputTokens: u.InputTokens, OutputTokens: u.OutputTokens}
	return Cost(fresh, rates) - Cost(u, rates)
}
