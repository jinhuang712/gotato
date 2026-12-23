package harness

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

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
		testkit.Eventually(t, "seed completes", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })
	}
	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "bench-parent"}); status != http.StatusAccepted {
		t.Fatalf("bench prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "bench completes", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == wantRuns })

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
	var inFlight atomic.Int32
	together := make(chan struct{})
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
			if int(inFlight.Add(1)) == count {
				close(together)
			}
			select {
			case <-together:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			time.Sleep(delay)
			return testkit.Text("ok"), nil
		}
	}, nil)

	parent := r.create(t.TempDir())
	start := time.Now()
	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "fanout-8"}); status != http.StatusAccepted {
		t.Fatalf("fanout prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "a Run whose helpers all go at once", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })
	wallMS = float64(time.Since(start)) / float64(time.Millisecond)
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
	testkit.Eventually(t, "boot completes", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })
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
	testkit.Eventually(t, "interrupt settles", func() bool { return r.h.Runner().ActiveRuns() == 0 })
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
	testkit.Eventually(t, "warmup idle", func() bool { return r.h.Runner().ActiveRuns() == 0 })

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
	testkit.Eventually(t, "batch drains", func() bool { return r.h.Runner().ActiveRuns() == 0 })

	if afterHeap > beforeHeap {
		heapKB = float64(afterHeap-beforeHeap) / float64(sessions) / 1024.0
	}
	if afterG > beforeG {
		goroutines = float64(afterG-beforeG) / float64(sessions)
	}
	return heapKB, goroutines
}

func snapshotRuntime() (heapAlloc uint64, goroutines int) {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc, runtime.NumGoroutine()
}
