package metrics

import (
	"cmp"
	"slices"

	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models/catalog"
)

// cost is what the trial's requests cost in US dollars at the rates its trace
// records, with the requests that wrote the Recaps of its compactions
// (recapCost) and those of its sub-agents (subagentCost). It is absent when the
// trace has no rates or a request does not report its tokens.
func cost(tr trace.Trace) *float64 {
	if tr.Env.Rates == nil {
		return nil
	}
	total := 0.0
	for _, r := range tr.Requests {
		if r.Usage == nil {
			return nil
		}
		total += tr.Env.Rates.Cost(*r.Usage)
	}
	for _, part := range []*float64{recapCost(tr), subagentCost(tr)} {
		if part != nil {
			total += *part
		}
	}
	return &total
}

// Spend is the dollars spent up to and with each request, at the trace's
// rates. A Recap is spent with the request its compaction came before, or with
// the last when none came after, and a sub-agent's requests are left out. It is
// absent when the trial's cost is.
func Spend(tr trace.Trace) []float64 {
	if cost(tr) == nil || len(tr.Requests) == 0 {
		return nil
	}
	recaps := make([]float64, len(tr.Requests))
	for _, m := range tr.Marks {
		recaps[min(max(m.Before, 0), len(recaps)-1)] += costOfRecap(m, *tr.Env.Rates)
	}
	out := make([]float64, len(tr.Requests))
	total := 0.0
	for i, r := range tr.Requests {
		total += tr.Env.Rates.Cost(*r.Usage) + recaps[i]
		out[i] = total
	}
	return out
}

// recapCost is what the requests that wrote the Recaps of the trial's
// compactions cost, the price of compacting beside what it saves. It is absent
// when the trace has no rates, and for a trial that neither compacted nor tried
// to.
func recapCost(tr trace.Trace) *float64 {
	compacts := func(m trace.Mark) bool {
		return m.Kind == trace.MarkCompaction || m.Kind == trace.MarkCompactionFailed
	}
	if tr.Env.Rates == nil || !slices.ContainsFunc(tr.Marks, compacts) {
		return nil
	}
	total := 0.0
	for _, m := range tr.Marks {
		total += costOfRecap(m, *tr.Env.Rates)
	}
	return &total
}

// costOfRecap is the cost of the request that wrote the Recap of m, or 0 for a
// mark with none.
func costOfRecap(m trace.Mark, rates catalog.Rates) float64 {
	if m.Recap == nil || m.Recap.Usage == nil {
		return 0
	}
	return rates.Cost(*m.Recap.Usage)
}

// subagentCost is the cost in US dollars of the spawned Sessions that told of
// their requests, each at the rates of its model. It is absent when the trace
// has no rates or no sub-agent told of its requests at a known rate;
// unpricedSubagents counts those it leaves out.
func subagentCost(tr trace.Trace) *float64 {
	if tr.Env.Rates == nil {
		return nil
	}
	total, seen := 0.0, false
	for _, c := range tr.Calls {
		if c.Subagent == nil || !c.Subagent.Reported() {
			continue
		}
		rates := subagentRates(*c.Subagent, tr.Env)
		if rates == nil {
			continue
		}
		// The usage adds up every request, while a tier goes by the size of one.
		tier := rates.At(cmp.Or(c.Subagent.PeakInputTokens, c.Subagent.InputTokens))
		total += catalog.Rates{Prices: tier}.Cost(c.Subagent.Usage)
		seen = true
	}
	if !seen {
		return nil
	}
	return &total
}

// unpricedSubagents counts the sub-agents that subagentCost leaves out: those
// whose spawn returned while they worked, which report no usage, and those on
// a model of no known rates.
func unpricedSubagents(tr trace.Trace) int {
	n := 0
	for _, c := range tr.Calls {
		if c.Subagent == nil {
			continue
		}
		unknown := c.Status == trace.StatusOK && !c.Subagent.Waited()
		if c.Subagent.Reported() {
			unknown = subagentRates(*c.Subagent, tr.Env) == nil
		}
		if unknown {
			n++
		}
	}
	return n
}

// subagentRates are the prices of the model u ran on: its own, or the trial's
// when it ran on the trial's model, or nil when they are not known.
func subagentRates(u trace.SubagentUsage, env trace.Env) *catalog.Rates {
	if u.Rates == nil && (u.Model == "" || u.Model == env.Model) {
		return env.Rates
	}
	return u.Rates
}
