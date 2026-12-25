package main

import (
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/eval/metrics"
)

// total is what a set of trials spent over what passed. It holds no median, as
// a median across different tasks means nothing.
type total struct {
	Trials int `json:"trials"`
	Passes int `json:"passes"`
	// CostUSD is the sum of the trials' costs, what was spent; it is absent
	// when a trial's is. CostPerSuccess is that over the trials that passed,
	// absent when none did.
	CostUSD        *float64 `json:"cost_usd,omitempty"`
	CostPerSuccess *float64 `json:"cost_per_success,omitempty"`
}

// summary is the readings of one task's trials.
type summary struct {
	total

	Task             string `json:"task"`
	FalseCompletions int    `json:"false_completions"`
	TimedOut         int    `json:"timed_out"`
	// Readings are each reading's spread over the trials that report it, by
	// name; a reading no trial reports is absent.
	Readings map[string]metrics.Spread `json:"readings,omitempty"`
	// CompactionErrors are what the failed compactions of the trials said,
	// their cause and text, each with how many failed so; a canceled one is
	// left out.
	CompactionErrors map[string]int `json:"compaction_errors,omitempty"`
}

// runReport is a run's report: a summary per task and the run's total.
type runReport struct {
	Tasks []summary `json:"tasks"`
	Total total     `json:"total"`
}

// column is a fixed reading: its name, its title in the table, how its
// values are written, and how it is read from a trial.
type column struct {
	key, title string
	format     func(float64) string
	of         func(trial) *float64
}

// columns are the fixed readings, in the order the table and the JSON
// list them.
var columns = []column{
	{"wall_seconds", "WALL S", oneDecimal, func(t trial) *float64 { return t.Metrics.WallSeconds }},
	{"waited_seconds", "WAITED S", oneDecimal, func(t trial) *float64 { return t.Trace.Process.WaitedSeconds }},
	{"requests", "REQUESTS", plain, func(t trial) *float64 { return number(t.Metrics.Requests) }},
	{"tool_calls", "CALLS", plain, func(t trial) *float64 { return number(t.Metrics.ToolCalls) }},
	{"wasted_calls", "WASTED", plain, func(t trial) *float64 { return number(t.Metrics.WastedCalls) }},
	{"rereads", "REREADS", plain, func(t trial) *float64 { return number(t.Metrics.Rereads) }},
	{"tool_errors", "ERRORS", plain, func(t trial) *float64 { return number(t.Metrics.ToolErrors) }},
	{"recovered_errors", "RECOVERED", plain, func(t trial) *float64 { return number(t.Metrics.RecoveredErrors) }},
	{"cost_usd", "COST", cost, func(t trial) *float64 { return t.Metrics.CostUSD }},
	{"unpriced_requests", "UNPRICED", plain, func(t trial) *float64 { return number(t.Metrics.UnpricedRequests) }},
	{"score", "SCORE", percent, func(t trial) *float64 { return t.Metrics.Score }},
	{"compactions", "COMPACTIONS", plain, func(t trial) *float64 { return number(t.Metrics.Compactions) }},
	{"merges", "MERGES", plain, func(t trial) *float64 { return number(t.Metrics.Merges) }},
	{"compaction_failures", "FAILED COMPACTIONS", plain, func(t trial) *float64 { return number(t.Metrics.CompactionFailures) }},
	{"compaction_seconds", "COMPACTION S", oneDecimal, func(t trial) *float64 { return t.Metrics.CompactionSeconds }},
	{"recap_cost_usd", "RECAP COST", cost, func(t trial) *float64 { return t.Metrics.RecapCostUSD }},
	{"cache_hit_rate", "CACHE HIT", percent, func(t trial) *float64 { return t.Metrics.CacheHitRate }},
	{"steady_cache_hit_rate", "STEADY HIT", percent, func(t trial) *float64 { return t.Metrics.SteadyCacheHitRate }},
	{"context_growth", "GROWTH/REQ", rounded, func(t trial) *float64 { return t.Metrics.ContextGrowth }},
	{"cache_breaks", "CACHE BREAKS", plain, func(t trial) *float64 { return optionalNumber(t.Metrics.CacheBreaks) }},
	{"tool_result_share", "TOOL SHARE", percent, func(t trial) *float64 { return t.Metrics.ToolResultShare }},
	{"peak_context_tokens", "PEAK CTX", rounded, func(t trial) *float64 { return optionalNumber(t.Metrics.PeakContextTokens) }},
	{"subagents", "SUBAGENTS", plain, func(t trial) *float64 { return number(t.Metrics.Subagents) }},
	{"subagent_turns", "SUB TURNS", plain, func(t trial) *float64 { return number(t.Metrics.SubagentTurns) }},
	{"subagent_cost_usd", "SUB COST", cost, func(t trial) *float64 { return t.Metrics.SubagentCostUSD }},
	{"unpriced_subagents", "SUB UNPRICED", plain, func(t trial) *float64 { return number(t.Metrics.UnpricedSubagents) }},
	{"spawn_latency_ms", "SPAWN MS", oneDecimal, func(t trial) *float64 { return t.Metrics.SpawnLatencyMS }},
	{"bytes_after_spawn", "BYTES AFTER SPAWN", rounded, func(t trial) *float64 { return optionalNumber(t.Metrics.BytesAfterSpawn) }},
	// These are read from the trace, so that a run from before they were
	// readings has them too.
	{"failed_recaps", "FAILED RECAPS", plain, func(t trial) *float64 { return number(metrics.FailedRecaps(t.Trace.Marks)) }},
	{"tool_result_bytes", "RESULT BYTES", plain, func(t trial) *float64 { return optionalNumber(metrics.ToolResultBytes(t.Trace.Requests)) }},
	{"compaction_tokens_removed", "TOKENS REMOVED", plain, func(t trial) *float64 { return optionalNumber(metrics.CompactionTokensRemoved(t.Trace.Marks)) }},
}

// reading is one named value of a trial.
type reading struct {
	name  string
	value float64
}

// readingsOf is a trial's readings: the fixed ones it reports, in the
// order of columns, then its counts by name.
func readingsOf(t trial) []reading {
	var out []reading
	for _, c := range columns {
		if v := c.of(t); v != nil {
			out = append(out, reading{c.key, *v})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(t.Metrics.Counts)) {
		out = append(out, reading{name, float64(t.Metrics.Counts[name])})
	}
	return out
}

// number is n as a reading.
func number(n int) *float64 {
	return new(float64(n))
}

// optionalNumber is *n as a reading, absent when n is.
func optionalNumber(n *int) *float64 {
	if n == nil {
		return nil
	}
	return number(*n)
}

// summarize reads trials per task, in the order tasks first appear, and
// totals them.
func summarize(trials []trial) runReport {
	order, byTask := groupBy(trials, func(t trial) string { return t.Task })
	rep := runReport{Total: totalOf(trials)}
	for _, id := range order {
		rep.Tasks = append(rep.Tasks, summaryOf(id, byTask[id]))
	}
	return rep
}

// groupBy is the items of each key, and the keys in the order they first
// appear.
func groupBy[T any](items []T, key func(T) string) ([]string, map[string][]T) {
	groups := map[string][]T{}
	var order []string
	for _, item := range items {
		k := key(item)
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], item)
	}
	return order, groups
}

// summaryOf reads one task's trials.
func summaryOf(id string, trials []trial) summary {
	s := summary{Task: id, total: totalOf(trials), Readings: spreadsOf(trials)}
	for _, t := range trials {
		if t.Metrics.FalseCompletion {
			s.FalseCompletions++
		}
		if t.Trace.Process.TimedOut {
			s.TimedOut++
		}
		s.CompactionErrors = addFailures(s.CompactionErrors, t.Trace.Marks)
	}
	return s
}

// totalOf is the total of trials.
func totalOf(trials []trial) total {
	sum := total{Trials: len(trials), CostUSD: new(0.0)}
	for _, t := range trials {
		if t.Metrics.Pass {
			sum.Passes++
		}
		switch {
		case t.Metrics.CostUSD == nil:
			sum.CostUSD = nil
		case sum.CostUSD != nil:
			*sum.CostUSD += *t.Metrics.CostUSD
		}
	}
	if sum.CostUSD != nil && sum.Passes > 0 {
		sum.CostPerSuccess = new(*sum.CostUSD / float64(sum.Passes))
	}
	return sum
}

// spreadsOf is the spread of each reading over the trials that report it.
func spreadsOf(trials []trial) map[string]metrics.Spread {
	values := map[string][]float64{}
	for _, t := range trials {
		for _, r := range readingsOf(t) {
			values[r.name] = append(values[r.name], r.value)
		}
	}
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]metrics.Spread, len(values))
	for name, vs := range values {
		out[name] = *metrics.SpreadOf(vs)
	}
	return out
}

// readingOrder is the names of the readings of any of sets: the fixed ones
// in the order of columns, then the others, the counts, by name.
func readingOrder(sets ...map[string]metrics.Spread) []string {
	fixed := map[string]bool{}
	var order []string
	for _, c := range columns {
		fixed[c.key] = true
		if anyHas(sets, c.key) {
			order = append(order, c.key)
		}
	}
	others := map[string]bool{}
	for _, set := range sets {
		for name := range set {
			if !fixed[name] {
				others[name] = true
			}
		}
	}
	return append(order, slices.Sorted(maps.Keys(others))...)
}

// anyHas reports whether one of sets holds key.
func anyHas(sets []map[string]metrics.Spread, key string) bool {
	for _, set := range sets {
		if _, ok := set[key]; ok {
			return true
		}
	}
	return false
}

// isColumn reports whether name is a fixed reading.
func isColumn(name string) bool {
	return slices.ContainsFunc(columns, func(c column) bool { return c.key == name })
}
