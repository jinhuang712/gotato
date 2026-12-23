package metrics

import (
	"slices"

	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models/catalog"
)

const (
	spawnToolID = "spawn"
	// modeWait is the mode of a spawn whose result is the sub-agent's answer.
	// In any other mode the call returns while the sub-agent works. A record
	// made before the modes names none, and waited.
	modeWait = "wait"
)

// PeakContextTokens is the largest single-request prompt size in requests,
// absent when no request reports input tokens.
func PeakContextTokens(requests []trace.Request) *int {
	var peak uint64
	seen := false
	for _, r := range requests {
		if r.InputTokens == nil {
			continue
		}
		peak = max(peak, *r.InputTokens)
		seen = true
	}
	if !seen {
		return nil
	}
	v := int(peak)
	return &v
}

// Subagents counts executed spawn calls and sums synchronous child model
// requests recorded in their sub-agent telemetry.
func Subagents(calls []trace.Call) (spawns, turns int) {
	for _, c := range calls {
		if c.Tool != spawnToolID || c.Refused() {
			continue
		}
		spawns++
		if c.Subagent != nil {
			turns += c.Subagent.Turns
		}
	}
	return spawns, turns
}

// BytesAfterSpawn is how many bytes of Tool Results the main session took in
// after its first sub-agent answered, those of further spawns left out. It is
// what delegating did not save, absent when no sub-agent answered a spawn: a
// trace does not say when one in the background did.
func BytesAfterSpawn(calls []trace.Call) *int {
	first := slices.IndexFunc(calls, func(c trace.Call) bool {
		return c.Tool == spawnToolID && c.Status == trace.StatusOK && c.Subagent != nil && waited(c.Subagent)
	})
	if first < 0 {
		return nil
	}
	total := 0
	for _, c := range calls[first+1:] {
		// A call of the same reply was made before the answer was read.
		beside := c.Request != 0 && c.Request == calls[first].Request
		if c.Tool != spawnToolID && c.ResultBytes != nil && !beside {
			total += *c.ResultBytes
		}
	}
	return &total
}

func waited(u *trace.SubagentUsage) bool { return u.Mode == "" || u.Mode == modeWait }

// SpawnLatencyMS is the median D2.L4 spawn latency in milliseconds across
// spawn calls that reported one, absent when none did.
func SpawnLatencyMS(calls []trace.Call) *float64 {
	var samples []float64
	for _, c := range calls {
		if c.Subagent != nil && c.Subagent.SpawnLatencyMS != nil {
			samples = append(samples, *c.Subagent.SpawnLatencyMS)
		}
	}
	s := SpreadOf(samples)
	if s == nil {
		return nil
	}
	v := s.Median
	return &v
}

// SubagentCost is the cost in US dollars of the synchronous spawned sessions
// recorded on tr.Calls, each at the rates of its model. It is absent when the
// trace has no rates or no spawn call reports child token usage at a known
// rate; UnpricedSubagents counts those it leaves out.
func SubagentCost(tr trace.Trace) *float64 {
	if tr.Env.Rates == nil {
		return nil
	}
	total, seen := 0.0, false
	for _, c := range tr.Calls {
		if !hasSubagentUsage(c.Subagent) {
			continue
		}
		rates := subagentRates(c.Subagent, tr.Env)
		if rates == nil {
			continue
		}
		total += subagentCallCost(c.Subagent, *rates)
		seen = true
	}
	if !seen {
		return nil
	}
	return &total
}

// UnpricedSubagents counts the sub-agents that SubagentCost leaves out: those
// whose spawn returned while they worked, which report no usage, and those on
// a model of no known rates.
func UnpricedSubagents(tr trace.Trace) int {
	n := 0
	for _, c := range tr.Calls {
		u := c.Subagent
		switch {
		case u == nil:
		case hasSubagentUsage(u):
			if subagentRates(u, tr.Env) == nil {
				n++
			}
		case c.Status == trace.StatusOK && !waited(u):
			n++
		}
	}
	return n
}

// subagentRates are the prices of the model u ran on: its own, or the trial's
// when it ran on the trial's model, or nil when they are not known.
func subagentRates(u *trace.SubagentUsage, env trace.Env) *catalog.Rates {
	if u.Rates == nil && (u.Model == "" || u.Model == env.Model) {
		return env.Rates
	}
	return u.Rates
}

func hasSubagentUsage(u *trace.SubagentUsage) bool {
	return u != nil && (u.Turns > 0 || u.InputTokens > 0 || u.OutputTokens > 0)
}

func subagentCallCost(u *trace.SubagentUsage, rates catalog.Rates) float64 {
	if u == nil || (u.InputTokens == 0 && u.OutputTokens == 0) {
		return 0
	}
	prompt := u.PeakInputTokens
	if prompt == 0 {
		prompt = u.InputTokens
	}
	rates = TierOf(rates, prompt)
	fresh := uint64(0)
	if u.InputTokens > u.CacheReadTokens+u.CacheWriteTokens {
		fresh = u.InputTokens - u.CacheReadTokens - u.CacheWriteTokens
	}
	return (float64(fresh)*rates.Input + float64(u.CacheReadTokens)*rates.CacheRead +
		float64(u.CacheWriteTokens)*rates.CacheWrite + float64(u.OutputTokens)*rates.Output) / perMillion
}
