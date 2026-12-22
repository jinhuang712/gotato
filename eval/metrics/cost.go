package metrics

import (
	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models/catalog"
)

// perMillion is the count of tokens catalog.Rates are priced per, and
// msPerSecond converts milliseconds to seconds.
const (
	perMillion  = 1e6
	msPerSecond = 1000
)

// Cost is what the trial's requests cost in US dollars at the rates its
// trace records, each request at the tier its prompt size falls in, with the
// requests that wrote the Recaps of its compactions (RecapCost) and any
// synchronous spawned sessions (SubagentCost). The input sent fresh is the
// input less what was read from or written to the cache. It is absent when
// the trace has no rates or a request does not report its input and output
// tokens.
//
// It is the definition the desktop app prices a Turn by
// (harness/timeline.Cost), taken over catalog.Rates.
func Cost(tr trace.Trace) *float64 {
	total := RecapCost(tr)
	if total == nil {
		return nil
	}
	for _, r := range tr.Requests {
		if r.InputTokens == nil || r.OutputTokens == nil {
			return nil
		}
		*total += requestCost(r, *tr.Env.Rates)
	}
	if sub := SubagentCost(tr); sub != nil {
		*total += *sub
	}
	return total
}

// RecapCost is what the requests that wrote the Recaps of the trial's
// compactions cost, the price of compacting beside what it saves. It is
// absent when the trace has no rates.
func RecapCost(tr trace.Trace) *float64 {
	if tr.Env.Rates == nil {
		return nil
	}
	total := 0.0
	for _, m := range tr.Marks {
		total += recapCost(m, *tr.Env.Rates)
	}
	return &total
}

// recapCost is the cost of the request that wrote the Recap of m, or 0 for a
// mark with none.
func recapCost(m trace.Mark, rates catalog.Rates) float64 {
	if m.Recap == nil || m.Recap.InputTokens == nil || m.Recap.OutputTokens == nil {
		return 0
	}
	return requestCost(*m.Recap, rates)
}

// Compactions counts the trial's compactions that closed a Segment, and
// merges those that merged the oldest Segments into one.
func Compactions(marks []trace.Mark) (closed, merges int) {
	for _, m := range marks {
		switch {
		case m.Kind != trace.MarkCompaction:
		case m.Merged > 0:
			merges++
		default:
			closed++
		}
	}
	return closed, merges
}

// FailedCompactions counts the trial's compactions that failed, but for
// those canceled, which a new message cancels by design.
func FailedCompactions(marks []trace.Mark) int {
	failed := 0
	for _, m := range marks {
		if m.Kind == trace.MarkCompactionFailed && m.Cause != canceledCause {
			failed++
		}
	}
	return failed
}

// CompactionSeconds is the total wall seconds spent in compactions (and
// non-canceled failed compactions) that reported duration. It is absent when
// no compaction mark reports a duration.
func CompactionSeconds(marks []trace.Mark) *float64 {
	totalMS, seen := 0.0, false
	for _, m := range marks {
		if m.DurationMS == nil {
			continue
		}
		if m.Kind == trace.MarkCompaction || (m.Kind == trace.MarkCompactionFailed && m.Cause != canceledCause) {
			totalMS += *m.DurationMS
			seen = true
		}
	}
	if !seen {
		return nil
	}
	secs := totalMS / msPerSecond
	return &secs
}

// canceledCause is the error code of a compaction that was canceled.
const canceledCause = "canceled"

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
