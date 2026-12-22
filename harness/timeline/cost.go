package timeline

import (
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// Sum adds up the usage of turns.
func Sum(turns []TurnUsage) models.Usage {
	var total models.Usage
	for _, t := range turns {
		total = addUsage(total, t.Usage)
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

// perMillion is the count of tokens Rates are priced per.
const perMillion = 1e6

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

// Cost is what u costs at rates, in US dollars, at the tier its prompt size
// falls in.
func Cost(u models.Usage, rates contract.Rates) float64 { return CostBy(u, rates).Total() }

// CostBy splits Cost by kind of token. The input sent fresh is the input
// less what was read from or written to the cache.
func CostBy(u models.Usage, rates contract.Rates) CostSplit {
	rates = rates.At(u.InputTokens)
	cached := u.CacheReadTokens + u.CacheWriteTokens
	fresh := uint64(0)
	if u.InputTokens > cached {
		fresh = u.InputTokens - cached
	}
	return CostSplit{
		Output: float64(u.OutputTokens) * rates.Output / perMillion,
		Input:  (float64(fresh)*rates.Input + float64(u.CacheWriteTokens)*rates.CacheWrite) / perMillion,
		Cached: float64(u.CacheReadTokens) * rates.CacheRead / perMillion,
	}
}

// Saved is what the prompt cache saved on u at rates: what u would have cost
// with every input token sent fresh, less what it cost. It is below 0 while
// what was written to the cache has not been read, as writing costs more than
// plain input.
func Saved(u models.Usage, rates contract.Rates) float64 {
	c := CostBy(u, rates)
	return float64(u.InputTokens)*rates.At(u.InputTokens).Input/perMillion - c.Input - c.Cached
}

func addUsage(total, u models.Usage) models.Usage {
	total.InputTokens += u.InputTokens
	total.OutputTokens += u.OutputTokens
	total.TotalTokens += u.TotalTokens
	total.CacheReadTokens += u.CacheReadTokens
	total.CacheWriteTokens += u.CacheWriteTokens
	return total
}
