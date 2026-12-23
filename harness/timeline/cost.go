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
// cache, between 0 and 1. InputTokens holds the cached tokens too, read and
// written, so the share is CacheReadTokens over InputTokens.
func CacheRate(u models.Usage) float64 {
	if u.InputTokens == 0 {
		return 0
	}
	return float64(u.CacheReadTokens) / float64(u.InputTokens)
}

// InputSplit is the input tokens of a usage by what the prompt cache did with
// them. The provider counts the first two inside its input tokens.
type InputSplit struct {
	// Read is the tokens read from the cache, Written those written to it, and
	// Fresh all the others.
	Read, Written, Fresh uint64
}

// SplitInput splits the input of u.
func SplitInput(u models.Usage) InputSplit {
	split := InputSplit{Read: u.CacheReadTokens, Written: u.CacheWriteTokens}
	split.Fresh = u.InputTokens - min(u.InputTokens, split.Read+split.Written)
	return split
}

// CostSplit is what a usage costs by kind of token, in US dollars: its input, as
// InputSplit has it, and its output.
type CostSplit struct{ Read, Written, Fresh, Output float64 }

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
	input := SplitInput(u)
	return CostSplit{
		Read:    atSize.Cost(models.Usage{CacheReadTokens: input.Read}),
		Written: atSize.Cost(models.Usage{CacheWriteTokens: input.Written}),
		Fresh:   atSize.Cost(models.Usage{InputTokens: input.Fresh}),
		Output:  atSize.Cost(models.Usage{OutputTokens: u.OutputTokens}),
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
