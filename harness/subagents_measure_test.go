package harness

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

const (
	subagentMeasureEnv    = "GOTATO_MEASURE"
	subagentMeasureOutEnv = "GOTATO_MEASURE_OUT"
	measureOutputBytes    = 16 << 10
	measureAgentsBytes    = 24 << 10
)

type subagentMeasurePlan struct {
	spawnSamples   int
	parallelCount  int
	parallelDelay  time.Duration
	interruptCount int
	heapSessions   int
}

func currentMeasurePlan() subagentMeasurePlan {
	if os.Getenv(subagentMeasureEnv) != "" {
		return subagentMeasurePlan{
			spawnSamples:   15,
			parallelCount:  8,
			parallelDelay:  500 * time.Millisecond,
			interruptCount: 5,
			heapSessions:   16,
		}
	}
	return subagentMeasurePlan{
		spawnSamples:   2,
		parallelCount:  4,
		parallelDelay:  120 * time.Millisecond,
		interruptCount: 1,
		heapSessions:   4,
	}
}

type subagentMeasure struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Value float64 `json:"value"`
	Unit  string  `json:"unit"`
	How   string  `json:"how"`
}

// TestMeasureSubagents runs deterministic $0 Tier-0 subagent probes (spawn
// latency, parallel speedup, interrupt wakeup, marginal heap/goroutines,
// Turn-1 shared prompt prefix, and output="none" suppression) and writes
// subagents.json when GOTATO_MEASURE_OUT is set.
func TestMeasureSubagents(t *testing.T) {
	plan := currentMeasurePlan()
	freshP50, freshP95 := measureSpawnLatency(t, contract.SpawnContextFresh, plan.spawnSamples)
	forkP50, forkP95 := measureSpawnLatency(t, contract.SpawnContextFork, plan.spawnSamples)
	speedup, parWall := measureParallelSpeedup(t, plan.parallelCount, plan.parallelDelay)
	intP50 := measureSendInterruptLatency(t, plan.interruptCount)
	heapKB, goroutines := measureConcurrentFootprint(t, plan.heapSessions)
	prefixBytes, prefixPct := measureSharedPrefix(t)
	suppressPct := measureOutputNoneSuppression(t)

	ms := []subagentMeasure{
		{
			ID: "spawn_fresh_p50_ms", Name: "Spawn latency (fresh, p50)",
			Value: freshP50, Unit: "ms",
			How: fmt.Sprintf("D2.L4 median spawn_latency_ms across %d sequential fresh spawn(wait) calls (durable file store)", plan.spawnSamples),
		},
		{
			ID: "spawn_fresh_p95_ms", Name: "Spawn latency (fresh, p95)",
			Value: freshP95, Unit: "ms",
			How: fmt.Sprintf("D2.L4 p95 spawn_latency_ms across %d sequential fresh spawn(wait) calls (durable file store)", plan.spawnSamples),
		},
		{
			ID: "spawn_fork_p50_ms", Name: "Spawn latency (fork, p50)",
			Value: forkP50, Unit: "ms",
			How: fmt.Sprintf("D2.L4 median spawn_latency_ms across %d sequential fork spawn(wait) calls from seeded parent", plan.spawnSamples),
		},
		{
			ID: "spawn_fork_p95_ms", Name: "Spawn latency (fork, p95)",
			Value: forkP95, Unit: "ms",
			How: fmt.Sprintf("D2.L4 p95 spawn_latency_ms across %d sequential fork spawn(wait) calls from seeded parent", plan.spawnSamples),
		},
		{
			ID: "parallel_8x_speedup", Name: fmt.Sprintf("Parallel %dx speedup", plan.parallelCount),
			Value: speedup, Unit: "x",
			How: fmt.Sprintf("D4.B5 proxy: (%d x %dms) / %.1fms actual wall time for %d concurrent spawn(wait) calls incl. durable file store",
				plan.parallelCount, plan.parallelDelay.Milliseconds(), parWall, plan.parallelCount),
		},
		{
			ID: "send_interrupt_p50_ms", Name: "Cross-session send(interrupt) wakeup (p50)",
			Value: intP50, Unit: "ms",
			How: fmt.Sprintf("D4.B6 proxy: median ms from send(interrupt) start to target Session next Turn arrival (%d runs)", plan.interruptCount),
		},
		{
			ID: "subagent_heap_kb", Name: "Marginal heap per live subagent",
			Value: heapKB, Unit: "KiB",
			How: fmt.Sprintf("D5.S4 proxy: post-GC HeapAlloc delta / %d across %d concurrent live spawned Sessions", plan.heapSessions, plan.heapSessions),
		},
		{
			ID: "subagent_goroutines", Name: "Goroutines per live subagent",
			Value: goroutines, Unit: "goroutines",
			How: fmt.Sprintf("runtime.NumGoroutine delta / %d across %d concurrent live spawned Sessions (0 extra OS processes)", plan.heapSessions, plan.heapSessions),
		},
		{
			ID: "shared_prefix_bytes", Name: "Fresh child shared Turn-1 prefix",
			Value: float64(prefixBytes), Unit: "bytes",
			How: "Byte-identical CacheKey + SystemInstructions + Tools + opening workspace_context and tools_offered shared with parent",
		},
		{
			ID: "shared_prefix_pct", Name: "Fresh child Turn-1 prefix share",
			Value: prefixPct, Unit: "%",
			How: "Shared static Turn-1 prefix bytes / total fresh child Turn-1 prompt bytes (with 24 KiB AGENTS.md)",
		},
		{
			ID: "output_none_suppression_pct", Name: "output=none parent payload reduction",
			Value: suppressPct, Unit: "%",
			How: fmt.Sprintf("Reduction of %d-byte child final reply returned to parent under output='none'", measureOutputBytes),
		},
	}
	writeSubagentMeasures(t, ms)
}

func percentile(samples []float64, p int) float64 {
	s := slices.Clone(samples)
	slices.Sort(s)
	idx := min(max((len(s)*p+99)/100, 1), len(s))
	return s[idx-1]
}

func writeSubagentMeasures(t *testing.T, ms []subagentMeasure) {
	t.Helper()
	for _, m := range ms {
		t.Logf("%s: %.3f %s (%s)", m.Name, m.Value, m.Unit, m.How)
	}
	dir := os.Getenv(subagentMeasureOutEnv)
	if dir == "" {
		return
	}
	data, err := json.MarshalIndent(ms, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "subagents.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}
