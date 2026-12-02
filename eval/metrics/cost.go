package metrics

import (
	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models/catalog"
)

// perMillion is the count of tokens catalog.Rates are priced per.
const perMillion = 1e6

// Cost is what the trial's requests cost in US dollars at the rates its
// trace records, each request at the tier its prompt size falls in. The
// input sent fresh is the input less what was read from or written to the
// cache. It is absent when the trace has no rates or a request does not
// report its input and output tokens.
//
// It is the definition the desktop app prices a Turn by
// (apps/desktop/timeline.Cost), taken over catalog.Rates.
func Cost(tr trace.Trace) *float64 {
	if tr.Env.Rates == nil {
		return nil
	}
	total := 0.0
	for _, r := range tr.Requests {
		if r.InputTokens == nil || r.OutputTokens == nil {
			return nil
		}
		total += requestCost(r, *tr.Env.Rates)
	}
	return &total
}

// requestCost is the cost of one request at rates.
func requestCost(r trace.Request, rates catalog.Rates) float64 {
	input, output := *r.InputTokens, *r.OutputTokens
	read, write := valueOf(r.CacheReadTokens), valueOf(r.CacheWriteTokens)
	rates = TierOf(rates, input)
	fresh := uint64(0)
	if input > read+write {
		fresh = input - read - write
	}
	return (float64(fresh)*rates.Input + float64(read)*rates.CacheRead +
		float64(write)*rates.CacheWrite + float64(output)*rates.Output) / perMillion
}

// TierOf is the rates of a request whose prompt holds prompt tokens: those of
// the largest tier the prompt is larger than, else the base rates.
func TierOf(rates catalog.Rates, prompt uint64) catalog.Rates {
	out, above := rates, 0
	for _, t := range rates.Tiers {
		if prompt > uint64(max(t.AboveTokens, 0)) && t.AboveTokens >= above {
			above = t.AboveTokens
			out = catalog.Rates{Input: t.Input, CacheRead: t.CacheRead, CacheWrite: t.CacheWrite, Output: t.Output}
		}
	}
	return out
}

// CostPerSuccess is the cost of a set of trials over the count that passed.
// It is absent when none passed or a trial's cost is absent.
func CostPerSuccess(results []Result) *float64 {
	total, passed := 0.0, 0
	for _, r := range results {
		if r.CostUSD == nil {
			return nil
		}
		total += *r.CostUSD
		if r.Pass {
			passed++
		}
	}
	if passed == 0 {
		return nil
	}
	per := total / float64(passed)
	return &per
}

// valueOf is *p, or 0 when p is nil.
func valueOf(p *uint64) uint64 {
	if p == nil {
		return 0
	}
	return *p
}
