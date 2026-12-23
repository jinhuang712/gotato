package metrics

import (
	"slices"

	"github.com/jinhuang712/gotato/eval/trace"
)

// subagents counts executed spawn calls and sums synchronous child model
// requests recorded in their sub-agent telemetry.
func subagents(calls []trace.Call) (spawns, turns int) {
	for _, c := range calls {
		if c.Tool != trace.ToolSpawn || c.Refused() {
			continue
		}
		spawns++
		if c.Subagent != nil {
			turns += c.Subagent.Turns
		}
	}
	return spawns, turns
}

// bytesAfterSpawn is how many bytes of Tool Results the main session took in
// after its first sub-agent answered, those of further spawns left out. It is
// what delegating did not save, absent when no sub-agent answered a spawn: a
// trace does not say when one in the background did.
func bytesAfterSpawn(calls []trace.Call) *int {
	first := slices.IndexFunc(calls, func(c trace.Call) bool {
		return c.Tool == trace.ToolSpawn && c.Status == trace.StatusOK && c.Subagent != nil && c.Subagent.Waited()
	})
	if first < 0 {
		return nil
	}
	total := 0
	for _, c := range calls[first+1:] {
		// A call of the same reply was made before the answer was read.
		beside := c.Request != 0 && c.Request == calls[first].Request
		if c.Tool != trace.ToolSpawn && c.ResultBytes != nil && !beside {
			total += *c.ResultBytes
		}
	}
	return &total
}

// spawnLatencyMS is the median D2.L4 spawn latency in milliseconds across
// spawn calls that reported one, absent when none did.
func spawnLatencyMS(calls []trace.Call) *float64 {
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
	return new(s.Median)
}
