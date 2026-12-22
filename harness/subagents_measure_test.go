package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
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
		{ID: "spawn_fresh_p50_ms", Name: "Spawn latency (fresh, p50)", Value: freshP50, Unit: "ms", How: fmt.Sprintf("D2.L4 median spawn_latency_ms across %d sequential fresh spawn(wait) calls (durable file store)", plan.spawnSamples)},
		{ID: "spawn_fresh_p95_ms", Name: "Spawn latency (fresh, p95)", Value: freshP95, Unit: "ms", How: fmt.Sprintf("D2.L4 p95 spawn_latency_ms across %d sequential fresh spawn(wait) calls (durable file store)", plan.spawnSamples)},
		{ID: "spawn_fork_p50_ms", Name: "Spawn latency (fork, p50)", Value: forkP50, Unit: "ms", How: fmt.Sprintf("D2.L4 median spawn_latency_ms across %d sequential fork spawn(wait) calls from seeded parent", plan.spawnSamples)},
		{ID: "spawn_fork_p95_ms", Name: "Spawn latency (fork, p95)", Value: forkP95, Unit: "ms", How: fmt.Sprintf("D2.L4 p95 spawn_latency_ms across %d sequential fork spawn(wait) calls from seeded parent", plan.spawnSamples)},
		{ID: "parallel_8x_speedup", Name: fmt.Sprintf("Parallel %dx speedup", plan.parallelCount), Value: speedup, Unit: "x", How: fmt.Sprintf("D4.B5 proxy: (%d x %dms) / %.1fms actual wall time for %d concurrent spawn(wait) calls incl. durable file store", plan.parallelCount, plan.parallelDelay.Milliseconds(), parWall, plan.parallelCount)},
		{ID: "send_interrupt_p50_ms", Name: "Cross-session send(interrupt) wakeup (p50)", Value: intP50, Unit: "ms", How: fmt.Sprintf("D4.B6 proxy: median ms from send(interrupt) start to target Session next Turn arrival (%d runs)", plan.interruptCount)},
		{ID: "subagent_heap_kb", Name: "Marginal heap per live subagent", Value: heapKB, Unit: "KiB", How: fmt.Sprintf("D5.S4 proxy: post-GC HeapAlloc delta / %d across %d concurrent live spawned Sessions", plan.heapSessions, plan.heapSessions)},
		{ID: "subagent_goroutines", Name: "Goroutines per live subagent", Value: goroutines, Unit: "goroutines", How: fmt.Sprintf("runtime.NumGoroutine delta / %d across %d concurrent live spawned Sessions (0 extra OS processes)", plan.heapSessions, plan.heapSessions)},
		{ID: "shared_prefix_bytes", Name: "Fresh child shared Turn-1 prefix", Value: float64(prefixBytes), Unit: "bytes", How: "Byte-identical CacheKey + SystemInstructions + Tools + opening workspace_context and tools_offered shared with parent"},
		{ID: "shared_prefix_pct", Name: "Fresh child Turn-1 prefix share", Value: prefixPct, Unit: "%", How: "Shared static Turn-1 prefix bytes / total fresh child Turn-1 prompt bytes (with 24 KiB AGENTS.md)"},
		{ID: "output_none_suppression_pct", Name: "output=none parent payload reduction", Value: suppressPct, Unit: "%", How: fmt.Sprintf("Reduction of %d-byte child final reply returned to parent under output='none'", measureOutputBytes)},
	}
	writeSubagentMeasures(t, ms)
}

func measureSpawnLatency(t *testing.T, ctxMode string, sampleCount int) (p50, p95 float64) {
	t.Helper()
	var step atomic.Int32
	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := lastUserText(req)
		switch {
		case strings.Contains(user, "seed-history"):
			return testkit.Text(strings.Repeat("context ", 1024)), nil
		case strings.Contains(user, "bench-parent"):
			i := int(step.Add(1)) - 1
			if i < sampleCount {
				callID := models.ToolCallID(fmt.Sprintf("sp-%s-%d", ctxMode, i))
				return testkit.ToolCalls(models.ToolCall{
					ID:        callID,
					ToolID:    contract.ToolSpawn,
					Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "worker-ping", Context: ctxMode}),
				}), nil
			}
			return testkit.Text("bench-done"), nil
		default:
			return testkit.Text("pong"), nil
		}
	}, nil)

	parent := r.create(t.TempDir())
	wantRuns := 1
	if ctxMode == contract.SpawnContextFork {
		wantRuns = 2
		if status, code := r.prompt(parent.ID, contract.Prompt{Text: "seed-history"}); status != http.StatusAccepted {
			t.Fatalf("seed prompt = %d %s", status, code)
		}
		eventually(t, "seed completes", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })
	}
	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "bench-parent"}); status != http.StatusAccepted {
		t.Fatalf("bench prompt = %d %s", status, code)
	}
	eventually(t, "bench completes", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == wantRuns })

	samples := make([]float64, 0, sampleCount)
	for i := range sampleCount {
		callID := models.ToolCallID(fmt.Sprintf("sp-%s-%d", ctxMode, i))
		tr, _ := r.findToolResult(parent.ID, callID)
		if tr == nil || tr.Status != models.ToolResultStatusOK {
			t.Fatalf("%s call %d failed: %+v", ctxMode, i, tr)
		}
		ms, err := strconv.ParseFloat(tr.Metadata[contract.MetaSpawnLatencyMS], 64)
		if err != nil || ms < 0 {
			t.Fatalf("%s call %d invalid %s=%q: %v", ctxMode, i, contract.MetaSpawnLatencyMS, tr.Metadata[contract.MetaSpawnLatencyMS], err)
		}
		samples = append(samples, ms)
	}
	return percentile(samples, 50), percentile(samples, 95)
}

func measureParallelSpeedup(t *testing.T, count int, delay time.Duration) (speedup, wallMS float64) {
	t.Helper()
	var inFlight, peak atomic.Int32
	r, _ := newFuncRig(t, func(ctx context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := lastUserText(req)
		atResult := lastIsToolResult(req)
		switch {
		case strings.Contains(user, "fanout-8") && !atResult:
			calls := make([]models.ToolCall, count)
			for i := range count {
				calls[i] = models.ToolCall{
					ID:        models.ToolCallID(fmt.Sprintf("par-%d", i)),
					ToolID:    contract.ToolSpawn,
					Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: fmt.Sprintf("par-worker-%d", i)}),
				}
			}
			return testkit.ToolCalls(calls...), nil
		case strings.Contains(user, "fanout-8"):
			return testkit.Text("fanout-done"), nil
		default:
			cur := inFlight.Add(1)
			defer inFlight.Add(-1)
			recordPeak(&peak, cur)
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return testkit.Text("ok"), nil
		}
	}, nil)

	parent := r.create(t.TempDir())
	start := time.Now()
	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "fanout-8"}); status != http.StatusAccepted {
		t.Fatalf("fanout prompt = %d %s", status, code)
	}
	eventually(t, "fanout completes", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })
	wallMS = float64(time.Since(start)) / float64(time.Millisecond)
	if int(peak.Load()) < count {
		t.Fatalf("parallel concurrency peak = %d, want %d", peak.Load(), count)
	}
	seqMS := float64(count) * float64(delay.Milliseconds())
	return seqMS / wallMS, wallMS
}

func measureSendInterruptLatency(t *testing.T, count int) float64 {
	t.Helper()
	samples := make([]float64, 0, count)
	for range count {
		samples = append(samples, runSingleInterruptProbe(t))
	}
	return percentile(samples, 50)
}

func runSingleInterruptProbe(t *testing.T) float64 {
	t.Helper()
	peerReady := make(chan struct{}, 1)
	wakeup := make(chan time.Time, 1)
	var peerIDMu sync.Mutex
	var peerID string
	var sendStart atomic.Int64

	r, _ := newFuncRig(t, func(ctx context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := lastUserText(req)
		atResult := lastIsToolResult(req)
		switch {
		case strings.Contains(user, "boot-target") && !atResult:
			return testkit.ToolCalls(models.ToolCall{
				ID:        "sp-target",
				ToolID:    contract.ToolSpawn,
				Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "hold-stream", Mode: contract.SpawnModeDetach}),
			}), nil
		case strings.Contains(user, "boot-target"):
			return testkit.Text("booted"), nil
		case strings.Contains(user, "hold-stream"):
			signalOnce(peerReady)
			<-ctx.Done()
			return nil, ctx.Err()
		case strings.Contains(user, "fire-int") && !atResult:
			peerIDMu.Lock()
			to := peerID
			peerIDMu.Unlock()
			sendStart.Store(time.Now().UnixNano())
			return testkit.ToolCalls(models.ToolCall{
				ID:     "snd-int",
				ToolID: contract.ToolSend,
				Arguments: sendCallJSON(t, contract.SendArgs{
					To: to, Message: "wake-target", Delivery: contract.SendDeliveryInterrupt,
				}),
			}), nil
		case strings.Contains(user, "fire-int"):
			return testkit.Text("sent"), nil
		case strings.Contains(user, "wake-target"):
			select {
			case wakeup <- time.Now():
			default:
			}
			return testkit.Text("woken"), nil
		default:
			return testkit.Text("ok"), nil
		}
	}, nil)

	parent := r.create(t.TempDir())
	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "boot-target"}); status != http.StatusAccepted {
		t.Fatalf("boot prompt = %d %s", status, code)
	}
	eventually(t, "boot completes", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })
	tr, _ := r.findToolResult(parent.ID, "sp-target")
	if tr == nil || tr.Metadata[contract.MetaSessionID] == "" {
		t.Fatalf("missing sp-target session_id: %+v", tr)
	}
	peerIDMu.Lock()
	peerID = tr.Metadata[contract.MetaSessionID]
	peerIDMu.Unlock()
	select {
	case <-peerReady:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for detached peer to start")
	}

	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "fire-int"}); status != http.StatusAccepted {
		t.Fatalf("fire prompt = %d %s", status, code)
	}
	var arrived time.Time
	select {
	case arrived = <-wakeup:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for interrupted peer wakeup")
	}
	eventually(t, "interrupt settles", func() bool { return r.h.Runner().ActiveRuns() == 0 })
	return float64(arrived.Sub(time.Unix(0, sendStart.Load()))) / float64(time.Millisecond)
}

func measureConcurrentFootprint(t *testing.T, sessions int) (heapKB, goroutines float64) {
	t.Helper()
	var reached atomic.Int32
	allReady := make(chan struct{}, 1)
	release := make(chan struct{})

	r, _ := newFuncRig(t, func(ctx context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := lastUserText(req)
		atResult := lastIsToolResult(req)
		switch {
		case strings.Contains(user, "warmup") && !atResult:
			return testkit.ToolCalls(models.ToolCall{
				ID: "warm", ToolID: contract.ToolSpawn, Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "warm-child"}),
			}), nil
		case strings.Contains(user, "warmup"):
			return testkit.Text("warmed"), nil
		case strings.Contains(user, "spawn-batch") && !atResult:
			calls := make([]models.ToolCall, sessions)
			for i := range sessions {
				calls[i] = models.ToolCall{
					ID:        models.ToolCallID(fmt.Sprintf("bg-%d", i)),
					ToolID:    contract.ToolSpawn,
					Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: fmt.Sprintf("hold-child-%d", i), Mode: contract.SpawnModeDetach}),
				}
			}
			return testkit.ToolCalls(calls...), nil
		case strings.Contains(user, "spawn-batch"):
			return testkit.Text("launched"), nil
		case strings.Contains(user, "hold-child-"):
			if int(reached.Add(1)) == sessions {
				signalOnce(allReady)
			}
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return testkit.Text("released"), nil
		default:
			return testkit.Text("ok"), nil
		}
	}, nil)

	parent := r.create(t.TempDir())
	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "warmup"}); status != http.StatusAccepted {
		t.Fatalf("warmup = %d %s", status, code)
	}
	eventually(t, "warmup idle", func() bool { return r.h.Runner().ActiveRuns() == 0 })

	beforeHeap, beforeG := snapshotRuntime()
	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "spawn-batch"}); status != http.StatusAccepted {
		t.Fatalf("spawn-batch = %d %s", status, code)
	}
	select {
	case <-allReady:
	case <-time.After(5 * time.Second):
		t.Fatalf("only %d/%d children reached barrier", reached.Load(), sessions)
	}
	afterHeap, afterG := snapshotRuntime()
	close(release)
	eventually(t, "batch drains", func() bool { return r.h.Runner().ActiveRuns() == 0 })

	if afterHeap > beforeHeap {
		heapKB = float64(afterHeap-beforeHeap) / float64(sessions) / 1024.0
	}
	if afterG > beforeG {
		goroutines = float64(afterG-beforeG) / float64(sessions)
	}
	return heapKB, goroutines
}

func measureSharedPrefix(t *testing.T) (sharedBytes int, pct float64) {
	t.Helper()
	ws := t.TempDir()
	agents := "# Project Rules\n" + strings.Repeat("Rule line for prompt-cache prefix alignment verification.\n", measureAgentsBytes/58)
	if err := os.WriteFile(filepath.Join(ws, "AGENTS.md"), []byte(agents), 0o600); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}
	var mu sync.Mutex
	var parentReq, childReq models.ModelRequest
	var gotParent, gotChild bool

	reg := registry.New(registry.Config{GlobalDir: t.TempDir()})
	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := lastUserText(req)
		atResult := lastIsToolResult(req)
		switch {
		case strings.Contains(user, "prefix-parent") && !atResult:
			mu.Lock()
			parentReq, gotParent = req, true
			mu.Unlock()
			return testkit.ToolCalls(models.ToolCall{
				ID:        "sp-pref",
				ToolID:    contract.ToolSpawn,
				Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "prefix-child"}),
			}), nil
		case strings.Contains(user, "prefix-parent"):
			return testkit.Text("parent-ok"), nil
		default:
			mu.Lock()
			childReq, gotChild = req, true
			mu.Unlock()
			return testkit.Text("child-ok"), nil
		}
	}, func(c *testConfig) {
		c.ContextBuilder = reg.ContextBuilder()
		c.Pin = func(session models.SessionID, workspace string) (func(), error) {
			_, release, err := reg.Pin(session, workspace)
			return release, err
		}
		c.Versions = func(session models.SessionID) Versions {
			snap := reg.Held(session)
			if snap == nil {
				return Versions{}
			}
			return Versions{
				Workspace:     snap.WorkspaceVersion,
				Folders:       snap.FolderVersion,
				ContextHash:   snap.Hash,
				WorkspaceText: snap.WorkspaceSection,
				FoldersText:   snap.FoldersText,
				ContextText:   snap.WorkspaceContext,
			}
		}
	})

	parent := r.create(ws)
	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "prefix-parent"}); status != http.StatusAccepted {
		t.Fatalf("prefix prompt = %d %s", status, code)
	}
	eventually(t, "prefix completes", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })

	mu.Lock()
	defer mu.Unlock()
	if !gotParent || !gotChild {
		t.Fatalf("captured parent=%v child=%v, want both", gotParent, gotChild)
	}
	if parentReq.CacheKey == "" || childReq.CacheKey != parentReq.CacheKey {
		t.Fatalf("CacheKey mismatch: parent=%q child=%q", parentReq.CacheKey, childReq.CacheKey)
	}
	if childReq.SystemInstructions != parentReq.SystemInstructions {
		t.Fatal("fresh child SystemInstructions diverged from parent")
	}
	if !slices.Equal(toolNames(childReq.Tools), toolNames(parentReq.Tools)) {
		t.Fatalf("fresh child tools diverged: parent=%v child=%v", toolNames(parentReq.Tools), toolNames(childReq.Tools))
	}
	if len(parentReq.Messages) < 2 || len(childReq.Messages) < 2 {
		t.Fatalf("expected hoisted workspace_context message; parent=%d child=%d", len(parentReq.Messages), len(childReq.Messages))
	}
	parentCtx, childCtx := models.TextOf(parentReq.Messages[0]), models.TextOf(childReq.Messages[0])
	if parentReq.Messages[0].Role != models.RoleNotice || !strings.Contains(parentCtx, "Project Rules") || parentCtx != childCtx {
		t.Fatalf("fresh child opening workspace_context did not byte-match parent: parentRole=%s childRole=%s", parentReq.Messages[0].Role, childReq.Messages[0].Role)
	}
	toolsJSON, err := json.Marshal(childReq.Tools)
	if err != nil {
		t.Fatalf("marshal tools: %v", err)
	}
	// The prefix goes on over every opening message the two share: the workspace, then the tools behind call.
	sharedBytes = len(childReq.SystemInstructions) + len(toolsJSON)
	totalBytes, shared := sharedBytes, 0
	for i, message := range childReq.Messages {
		text := models.TextOf(message)
		totalBytes += len(text)
		if i == shared && i < len(parentReq.Messages) && text == models.TextOf(parentReq.Messages[i]) {
			sharedBytes += len(text)
			shared++
		}
	}
	opening := models.ModelRequest{Messages: childReq.Messages[:shared]}
	for _, tool := range subagentTools {
		if told(opening)[tool] == "" {
			t.Fatalf("the %d opening messages a fresh child shares with its parent do not define %s", shared, tool)
		}
	}
	return sharedBytes, float64(sharedBytes) * 100.0 / float64(totalBytes)
}

func measureOutputNoneSuppression(t *testing.T) float64 {
	t.Helper()
	verbose := strings.Repeat("A", measureOutputBytes)
	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := lastUserText(req)
		atResult := lastIsToolResult(req)
		switch {
		case strings.Contains(user, "suppress-parent") && !atResult:
			return testkit.ToolCalls(models.ToolCall{
				ID:        "sp-none",
				ToolID:    contract.ToolSpawn,
				Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "noisy-child", Output: contract.SpawnOutputNone}),
			}), nil
		case strings.Contains(user, "suppress-parent"):
			return testkit.Text("done"), nil
		default:
			return testkit.Text(verbose), nil
		}
	}, nil)

	parent := r.create(t.TempDir())
	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "suppress-parent"}); status != http.StatusAccepted {
		t.Fatalf("suppress prompt = %d %s", status, code)
	}
	eventually(t, "suppress completes", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })
	tr, returned := r.findToolResult(parent.ID, "sp-none")
	if tr == nil || tr.Status != models.ToolResultStatusOK {
		t.Fatalf("sp-none failed: %+v", tr)
	}
	pct := (1.0 - float64(len(returned))/float64(len(verbose))) * 100.0
	if pct < 99.0 {
		t.Fatalf("output=none suppression = %.2f%% (returned %d bytes of %d), want >= 99%%", pct, len(returned), len(verbose))
	}
	return pct
}

func snapshotRuntime() (heapAlloc uint64, goroutines int) {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc, runtime.NumGoroutine()
}

func recordPeak(peak *atomic.Int32, cur int32) {
	for {
		p := peak.Load()
		if cur <= p || peak.CompareAndSwap(p, cur) {
			return
		}
	}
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
