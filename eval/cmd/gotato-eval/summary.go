package main

import (
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/eval/metrics"
)

// summary is the readings of one task's trials.
type summary struct {
	Task             string `json:"task"`
	Trials           int    `json:"trials"`
	Passes           int    `json:"passes"`
	FalseCompletions int    `json:"false_completions"`
	TimedOut         int    `json:"timed_out"`
	// CostUSD is the sum of the trials' costs, what was spent; it is absent
	// when a trial's is.
	CostUSD        *float64 `json:"cost_usd,omitempty"`
	CostPerSuccess *float64 `json:"cost_per_success,omitempty"`
	// Readings are each reading's spread over the trials that report it, by
	// name; a reading no trial reports is absent.
	Readings map[string]metrics.Spread `json:"readings,omitempty"`
	// CompactionErrors are what the failed compactions of the trials said,
	// their cause and text, each with how many failed so; a canceled one is
	// left out, as metrics.FailedCompactions leaves it.
	CompactionErrors map[string]int `json:"compaction_errors,omitempty"`
}

// total is what a whole run spent over what passed. It holds no median, as
// a median across different tasks means nothing.
type total struct {
	Trials         int      `json:"trials"`
	Passes         int      `json:"passes"`
	CostUSD        *float64 `json:"cost_usd,omitempty"`
	CostPerSuccess *float64 `json:"cost_per_success,omitempty"`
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
	of         func(metrics.Result) *float64
}

// columns are the fixed readings, in the order the table and the JSON
// list them.
var columns = []column{
	{"wall_seconds", "WALL S", oneDecimal, func(m metrics.Result) *float64 { return m.WallSeconds }},
	{"requests", "REQUESTS", plain, func(m metrics.Result) *float64 { return number(m.Requests) }},
	{"tool_calls", "CALLS", plain, func(m metrics.Result) *float64 { return number(m.ToolCalls) }},
	{"wasted_calls", "WASTED", plain, func(m metrics.Result) *float64 { return number(m.WastedCalls) }},
	{"rereads", "REREADS", plain, func(m metrics.Result) *float64 { return number(m.Rereads) }},
	{"tool_errors", "ERRORS", plain, func(m metrics.Result) *float64 { return number(m.ToolErrors) }},
	{"recovered_errors", "RECOVERED", plain, func(m metrics.Result) *float64 { return number(m.RecoveredErrors) }},
	{"cost_usd", "COST", cost, func(m metrics.Result) *float64 { return m.CostUSD }},
	{"score", "SCORE", percentOf, func(m metrics.Result) *float64 { return m.Score }},
	{"compactions", "COMPACTIONS", plain, func(m metrics.Result) *float64 { return number(m.Compactions) }},
	{"merges", "MERGES", plain, func(m metrics.Result) *float64 { return number(m.Merges) }},
	{"compaction_failures", "FAILED COMPACTIONS", plain, func(m metrics.Result) *float64 { return number(m.CompactionFailures) }},
	{"compaction_seconds", "COMPACTION S", oneDecimal, func(m metrics.Result) *float64 { return m.CompactionSeconds }},
	{"recap_cost_usd", "RECAP COST", cost, func(m metrics.Result) *float64 { return m.RecapCostUSD }},
	{"cache_hit_rate", "CACHE HIT", percentOf, func(m metrics.Result) *float64 { return m.CacheHitRate }},
	{"steady_cache_hit_rate", "STEADY HIT", percentOf, func(m metrics.Result) *float64 { return m.SteadyCacheHitRate }},
	{"context_growth", "GROWTH/REQ", rounded, func(m metrics.Result) *float64 { return m.ContextGrowth }},
	{"cache_breaks", "CACHE BREAKS", plain, func(m metrics.Result) *float64 { return optionalNumber(m.CacheBreaks) }},
	{"tool_result_share", "TOOL SHARE", percentOf, func(m metrics.Result) *float64 { return m.ToolResultShare }},
	{"peak_context_tokens", "PEAK CTX", rounded, func(m metrics.Result) *float64 { return optionalNumber(m.PeakContextTokens) }},
	{"subagents", "SUBAGENTS", plain, func(m metrics.Result) *float64 { return number(m.Subagents) }},
	{"subagent_turns", "SUB TURNS", plain, func(m metrics.Result) *float64 { return number(m.SubagentTurns) }},
	{"subagent_cost_usd", "SUB COST", cost, func(m metrics.Result) *float64 { return m.SubagentCostUSD }},
	{"unpriced_subagents", "SUB UNPRICED", plain, func(m metrics.Result) *float64 { return number(m.UnpricedSubagents) }},
	{"spawn_latency_ms", "SPAWN MS", oneDecimal, func(m metrics.Result) *float64 { return m.SpawnLatencyMS }},
	{"bytes_after_spawn", "BYTES AFTER SPAWN", rounded, func(m metrics.Result) *float64 { return optionalNumber(m.BytesAfterSpawn) }},
}

// reading is one named value of a trial.
type reading struct {
	name  string
	value float64
}

// readingsOf is a trial's readings: the fixed ones it reports, in the
// order of columns, then its counts by name.
func readingsOf(m metrics.Result) []reading {
	var out []reading
	for _, c := range columns {
		if v := c.of(m); v != nil {
			out = append(out, reading{c.key, *v})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(m.Counts)) {
		out = append(out, reading{name, float64(m.Counts[name])})
	}
	return out
}

// number is n as a reading.
func number(n int) *float64 {
	v := float64(n)
	return &v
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
	s := summary{Task: id, Trials: len(trials)}
	results := make([]metrics.Result, len(trials))
	for i, t := range trials {
		results[i] = t.Metrics
		if t.Metrics.Pass {
			s.Passes++
		}
		if t.Metrics.FalseCompletion {
			s.FalseCompletions++
		}
		if t.Trace.Process.TimedOut {
			s.TimedOut++
		}
		s.CompactionErrors = addFailures(s.CompactionErrors, t.Trace.Marks)
	}
	s.CostUSD = totalCost(results)
	s.CostPerSuccess = metrics.CostPerSuccess(results)
	s.Readings = spreadsOf(trials)
	return s
}

// totalOf is the total of a run's trials.
func totalOf(trials []trial) total {
	sum := total{Trials: len(trials)}
	results := make([]metrics.Result, len(trials))
	for i, t := range trials {
		results[i] = t.Metrics
		if t.Metrics.Pass {
			sum.Passes++
		}
	}
	sum.CostUSD = totalCost(results)
	sum.CostPerSuccess = metrics.CostPerSuccess(results)
	return sum
}

// spreadsOf is the spread of each reading over the trials that report it.
func spreadsOf(trials []trial) map[string]metrics.Spread {
	values := map[string][]float64{}
	for _, t := range trials {
		for _, r := range readingsOf(t.Metrics) {
			values[r.name] = append(values[r.name], r.value)
		}
		// Derive these counts from the trace so saved runs stay comparable.
		if n := metrics.ToolResultBytes(t.Trace.Requests); n != nil {
			values["tool_result_bytes"] = append(values["tool_result_bytes"], float64(*n))
		}
		if n := metrics.CompactionTokensRemoved(t.Trace.Marks); n != nil {
			values["compaction_tokens_removed"] = append(values["compaction_tokens_removed"], float64(*n))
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

// totalCost is the sum of the trials' costs, absent when one is.
func totalCost(results []metrics.Result) *float64 {
	total := 0.0
	for _, r := range results {
		if r.CostUSD == nil {
			return nil
		}
		total += *r.CostUSD
	}
	return &total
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
