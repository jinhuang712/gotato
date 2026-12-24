package metrics

import (
	"cmp"
	"slices"

	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models/catalog"
)

// cost is what the trial's requests cost in US dollars at the rates its trace
// records, with the requests that wrote the Recaps of its compactions
// (recapCost) and those of its sub-agents (subagentCost). A request that names
// no tokens is left out, and unpricedRequests counts it. It is absent when the
// trace has no rates or none of its requests names its tokens.
func cost(tr trace.Trace) *float64 {
	if tr.Env.Rates == nil {
		return nil
	}
	if len(tr.Requests) > 0 && !slices.ContainsFunc(tr.Requests, reported) {
		return nil
	}
	total := 0.0
	for _, r := range tr.Requests {
		total += costOfRequest(&r, *tr.Env.Rates)
	}
	for _, part := range []*float64{recapCost(tr), subagentCost(tr)} {
		if part != nil {
			total += *part
		}
	}
	return &total
}

// reported reports whether r names its tokens.
func reported(r trace.Request) bool { return r.Usage != nil }

// costOfRequest is the cost of r, or 0 when there is none or it names no
// tokens.
func costOfRequest(r *trace.Request, rates catalog.Rates) float64 {
	if r == nil || !reported(*r) {
		return 0
	}
	return rates.Cost(*r.Usage)
}

// unpricedRequests counts the requests that cost leaves out, those that wrote a
// Recap among them.
func unpricedRequests(tr trace.Trace) int {
	n := 0
	for _, r := range tr.Requests {
		if !reported(r) {
			n++
		}
	}
	for _, m := range tr.Marks {
		if m.Recap != nil && !reported(*m.Recap) {
			n++
		}
	}
	return n
}

// Spend is the dollars spent up to and with each request, at the trace's
// rates. A Recap is spent with the request its compaction came before, or with
// the last when none came after, and a sub-agent's requests are left out, as is
// one that names no tokens. It is
// absent when the trial's cost is.
func Spend(tr trace.Trace) []float64 {
	if cost(tr) == nil || len(tr.Requests) == 0 {
		return nil
	}
	recaps := make([]float64, len(tr.Requests))
	for _, m := range tr.Marks {
		recaps[min(max(m.Before, 0), len(recaps)-1)] += costOfRequest(m.Recap, *tr.Env.Rates)
	}
	out := make([]float64, len(tr.Requests))
	total := 0.0
	for i, r := range tr.Requests {
		total += costOfRequest(&r, *tr.Env.Rates) + recaps[i]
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
		total += costOfRequest(m.Recap, *tr.Env.Rates)
	}
	return &total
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
