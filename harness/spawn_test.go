package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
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

func newFuncRig(t *testing.T, fn func(context.Context, models.ModelRequest) (testkit.Script, error), edit func(*testConfig)) (*rig, *testkit.FuncModel) {
	t.Helper()
	fm := testkit.NewFuncModel(fn)
	r := newRig(t, nil, func(c *testConfig) {
		c.NewModel = func(_, _ string) (models.Model, error) { return fm, nil }
		if edit != nil {
			edit(c)
		}
	})
	return r, fm
}

func spawnCallJSON(t *testing.T, args contract.SpawnArgs) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatalf("marshal spawn args: %v", err)
	}
	return raw
}

func toolNames(specs []models.ToolSpec) []string {
	names := make([]string, len(specs))
	for i, s := range specs {
		names[i] = s.ID
	}
	return names
}

func (r *rig) listAll() contract.SessionList {
	r.t.Helper()
	var list contract.SessionList
	if status := r.do(http.MethodGet, contract.RouteSessions+"?include_helpers=true", nil, &list); status != http.StatusOK {
		r.t.Fatalf("list include_helpers = %d", status)
	}
	return list
}

func (r *rig) findToolResult(sessionID string, callID models.ToolCallID) (*models.ToolResult, string) {
	r.t.Helper()
	for _, ev := range r.storedOf(sessionID) {
		if tr, ok := ev.(core.ToolResultCommitted); ok && tr.CallID == callID && tr.Message.ToolResult != nil {
			text := models.TextOf(tr.Message)
			if text == "" {
				text = tr.Message.ToolResult.SafeError
			}
			return tr.Message.ToolResult, text
		}
	}
	return nil, ""
}

// wantSpawnReport fails the test unless the spawn call answered with the
// Session of its metadata on the first line, and then exactly report.
func (r *rig) wantSpawnReport(sessionID string, callID models.ToolCallID, report string) {
	r.t.Helper()
	tr, text := r.findToolResult(sessionID, callID)
	if tr == nil || tr.Status != models.ToolResultStatusOK || tr.Metadata[contract.MetaSessionID] == "" {
		r.t.Fatalf("spawn %s = %+v text=%q, want an OK result with a session_id", callID, tr, text)
	}
	if want := "[spawn session=" + tr.Metadata[contract.MetaSessionID] + "]\n" + report; text != want {
		r.t.Errorf("spawn %s = %q, want %q", callID, text, want)
	}
}

func TestSpawnWaitParallelAndProgress(t *testing.T) {
	t.Parallel()
	var inFlight, peak atomic.Int32
	bothArrived := make(chan struct{})
	probe := testkit.NewFakeTool("child_probe", "probe-ok")

	r, _ := newFuncRig(t, func(ctx context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := testkit.UserText(req)
		results := testkit.ToolResults(req)
		switch {
		case strings.Contains(user, "parent-go") && len(results) == 0:
			return testkit.ToolCalls(
				models.ToolCall{ID: "sp1", ToolID: contract.ToolSpawn, Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "worker-alpha"})},
				models.ToolCall{ID: "sp2", ToolID: contract.ToolSpawn, Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "worker-beta"})},
			), nil
		case strings.Contains(user, "parent-go"):
			return testkit.Text("joined:" + strings.Join(results, "|")), nil
		case strings.Contains(user, "worker-alpha") && len(results) == 0:
			waitBarrier(ctx, &inFlight, &peak, bothArrived)
			return testkit.ToolCalls(models.ToolCall{ID: "p1", ToolID: "child_probe", Arguments: json.RawMessage(`{}`)}), nil
		case strings.Contains(user, "worker-alpha"):
			return testkit.Text("alpha-answer"), nil
		case strings.Contains(user, "worker-beta"):
			waitBarrier(ctx, &inFlight, &peak, bothArrived)
			return testkit.Text("beta-answer"), nil
		default:
			return testkit.Text("unexpected"), nil
		}
	}, func(c *testConfig) {
		c.Tools = []models.Tool{probe}
	})

	ws := t.TempDir()
	parent := r.create(ws)
	progress := collectSpawnProgress(t, r, parent.ID)
	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "parent-go"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	eventually(t, "parent completion", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })

	if peak.Load() < 2 {
		t.Fatalf("spawn concurrency peak = %d, want >= 2", peak.Load())
	}
	if !strings.Contains(progress(), "running child_probe") {
		t.Fatalf("expected child tool progress forwarded to parent, got %q", progress())
	}
	tr1, _ := r.findToolResult(parent.ID, "sp1")
	tr2, _ := r.findToolResult(parent.ID, "sp2")
	if tr1 == nil || tr2 == nil || tr1.Metadata[contract.MetaSessionID] == "" || tr2.Metadata[contract.MetaSessionID] == "" {
		t.Fatalf("missing spawn metadata: %+v / %+v", tr1, tr2)
	}
	if got := len(r.list().Sessions); got != 1 {
		t.Fatalf("default list sessions = %d, want 1 (helpers hidden)", got)
	}
	if got := len(r.listAll().Sessions); got != 3 {
		t.Fatalf("include_helpers sessions = %d, want 3", got)
	}
}

func waitBarrier(ctx context.Context, inFlight, peak *atomic.Int32, arrived chan struct{}) {
	cur := inFlight.Add(1)
	defer inFlight.Add(-1)
	for {
		p := peak.Load()
		if cur <= p || peak.CompareAndSwap(p, cur) {
			break
		}
	}
	if cur >= 2 {
		select {
		case <-arrived:
		default:
			close(arrived)
		}
		return
	}
	select {
	case <-arrived:
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
	}
}

func collectSpawnProgress(t *testing.T, r *rig, sessionID string) func() string {
	t.Helper()
	sub, err := r.h.Runner().SubscribeInstance(t.Context(), core.SubscribeBuffer(256))
	if err != nil {
		t.Fatalf("SubscribeInstance: %v", err)
	}
	t.Cleanup(func() { _ = sub.Close() })
	var mu sync.Mutex
	var buf strings.Builder
	go func() {
		for {
			ev, err := sub.Next(t.Context())
			if err != nil {
				return
			}
			if tp, ok := ev.(core.ToolProgress); ok && string(tp.SessionID) == sessionID {
				mu.Lock()
				buf.WriteString(tp.Text)
				mu.Unlock()
			}
		}
	}()
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		return buf.String()
	}
}

func TestSpawnForkWaitInheritsHistoryToolsAndEnforcesDepth(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var parentTools, childTools []string
	var childSawSecret, childSawOrientation bool

	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		allUsers := testkit.UserText(req)
		user := lastUserText(req)
		atResult := lastIsToolResult(req)
		results := testkit.ToolResults(req)
		switch {
		case strings.Contains(user, "seed-secret-42"):
			return testkit.Text("noted secret"), nil
		case strings.Contains(user, "fork-now") && !atResult:
			mu.Lock()
			parentTools = toolNames(req.Tools)
			mu.Unlock()
			return testkit.ToolCalls(models.ToolCall{
				ID:     "sf1",
				ToolID: contract.ToolSpawn,
				Arguments: spawnCallJSON(t, contract.SpawnArgs{
					Prompt:  "child-task",
					Context: contract.SpawnContextFork,
				}),
			}), nil
		case strings.Contains(user, "child-task") && !atResult:
			mu.Lock()
			childTools = toolNames(req.Tools)
			childSawSecret = strings.Contains(allUsers, "seed-secret-42")
			childSawOrientation = strings.Contains(user, "forked session split off mid-turn")
			mu.Unlock()
			// Child attempts a nested spawn; must be refused inside Execute while keeping identical tool list.
			return testkit.ToolCalls(models.ToolCall{
				ID:        "nested1",
				ToolID:    contract.ToolSpawn,
				Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "grandchild"}),
			}), nil
		case strings.Contains(user, "child-task"):
			return testkit.Text("child-done:" + results[len(results)-1]), nil
		default:
			return testkit.Text("parent-done:" + results[len(results)-1]), nil
		}
	}, nil)

	ws := t.TempDir()
	parent := r.create(ws)
	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "seed-secret-42"}); status != http.StatusAccepted {
		t.Fatalf("seed prompt = %d %s", status, code)
	}
	eventually(t, "seed complete", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })

	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "fork-now"}); status != http.StatusAccepted {
		t.Fatalf("fork prompt = %d %s", status, code)
	}
	eventually(t, "fork complete", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 2 })

	mu.Lock()
	defer mu.Unlock()
	if !childSawSecret || !childSawOrientation {
		t.Fatalf("childSawSecret=%v childSawOrientation=%v, want both true", childSawSecret, childSawOrientation)
	}
	if !slices.Equal(parentTools, childTools) {
		t.Fatalf("fork child tools = %v, want identical to parent %v", childTools, parentTools)
	}
	tr, trText := r.findToolResult(parent.ID, "sf1")
	if tr == nil || !strings.Contains(trText, "Maximum spawn depth reached") {
		t.Fatalf("expected nested spawn depth refusal in child output, got %+v text=%q", tr, trText)
	}
}

func TestSpawnDetachForkSurvivesParentDeleteAndHumanResetsDepth(t *testing.T) {
	t.Parallel()
	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := lastUserText(req)
		atResult := lastIsToolResult(req)
		results := testkit.ToolResults(req)
		switch {
		case strings.Contains(user, "launch-detach") && !atResult:
			return testkit.ToolCalls(models.ToolCall{
				ID:     "sd1",
				ToolID: contract.ToolSpawn,
				Arguments: spawnCallJSON(t, contract.SpawnArgs{
					Prompt:  "detached-job",
					Mode:    contract.SpawnModeDetach,
					Context: contract.SpawnContextFork,
				}),
			}), nil
		case strings.Contains(user, "launch-detach"):
			return testkit.Text("launched"), nil
		case strings.Contains(user, "human-now-spawn") && !atResult:
			return testkit.ToolCalls(models.ToolCall{
				ID:        "sub-after-human",
				ToolID:    contract.ToolSpawn,
				Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "grand-worker"}),
			}), nil
		case strings.Contains(user, "grand-worker"):
			return testkit.Text("grand-ok"), nil
		case strings.Contains(user, "human-now-spawn"):
			return testkit.Text("detached-replied:" + results[len(results)-1]), nil
		default:
			return testkit.Text("detached-initial-done"), nil
		}
	}, nil)

	parent := r.create(t.TempDir())
	if status, _ := r.prompt(parent.ID, contract.Prompt{Text: "launch-detach"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	eventually(t, "parent done", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })
	tr, _ := r.findToolResult(parent.ID, "sd1")
	if tr == nil {
		t.Fatal("missing detach spawn tool result")
	}
	childID := tr.Metadata[contract.MetaSessionID]
	eventually(t, "detach child done", func() bool {
		return r.runsEnded(childID, core.RunStatusCompleted) == 1 && r.h.Runner().ActiveRuns() == 0
	})

	// Detached session appears in default top-level list and survives parent deletion.
	info := r.session(childID)
	if info.SpawnMode != contract.SpawnModeDetach || info.CollabGroup == "" {
		t.Fatalf("detached session info = %+v", info)
	}
	eventually(t, "parent settled", func() bool { return !r.session(parent.ID).Running })
	if code := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, parent.ID), nil, nil); code/100 != 2 {
		t.Fatalf("delete parent = %d", code)
	}
	_ = r.session(childID)

	// Human prompt on detached session resets spawn_depth so it can spawn its own helpers.
	if status, code := r.prompt(childID, contract.Prompt{Text: "human-now-spawn"}); status != http.StatusAccepted {
		t.Fatalf("human prompt on detached = %d %s", status, code)
	}
	eventually(t, "detached human turn done", func() bool { return r.runsEnded(childID, core.RunStatusCompleted) == 2 })
	r.wantSpawnReport(childID, "sub-after-human", "grand-ok")
}

func TestSpawnNotifyWakesIdleParentOnce(t *testing.T) {
	t.Parallel()
	releaseChild := make(chan struct{})
	r, _ := newFuncRig(t, func(ctx context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := testkit.UserText(req)
		results := testkit.ToolResults(req)
		switch {
		case strings.Contains(user, "[spawn_callback"):
			return testkit.Text("parent-got-callback"), nil
		case strings.Contains(user, "start-bg") && len(results) == 0:
			return testkit.ToolCalls(models.ToolCall{
				ID:        "sn1",
				ToolID:    contract.ToolSpawn,
				Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "bg-worker", Mode: contract.SpawnModeNotify}),
			}), nil
		case strings.Contains(user, "start-bg"):
			return testkit.Text("parent-waiting-in-bg"), nil
		case strings.Contains(user, "bg-worker"):
			select {
			case <-releaseChild:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return testkit.Text("bg-finished-ok"), nil
		default:
			return testkit.Text("ok"), nil
		}
	}, nil)

	parent := r.create(t.TempDir())
	if status, _ := r.prompt(parent.ID, contract.Prompt{Text: "start-bg"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	eventually(t, "parent initial run done", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })
	tr, _ := r.findToolResult(parent.ID, "sn1")
	childID := tr.Metadata[contract.MetaSessionID]

	close(releaseChild)
	eventually(t, "parent woken by callback", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 2 })
	eventually(t, "child marked notified", func() bool { return r.metadata(childID)[contract.SessionNotified] == "true" })

	// Derived reconciliation must not double-deliver once notified is persisted.
	r.h.reconcilePendingNotifies(parent.ID)
	time.Sleep(50 * time.Millisecond)
	if got := r.runsEnded(parent.ID, core.RunStatusCompleted); got != 2 {
		t.Fatalf("parent runs after redundant reconcile = %d, want 2", got)
	}
}

func TestSpawnNotifyRespectsHumanStoppedAndClearsOnPrompt(t *testing.T) {
	t.Parallel()
	parentHeld := make(chan struct{})
	releaseChild := make(chan struct{})
	r, _ := newFuncRig(t, func(ctx context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := testkit.UserText(req)
		results := testkit.ToolResults(req)
		switch {
		case strings.Contains(user, "resume-by-human"):
			return testkit.Text("resumed"), nil
		case strings.Contains(user, "stop-me") && len(results) == 0:
			return testkit.ToolCalls(models.ToolCall{
				ID:        "sn-stop",
				ToolID:    contract.ToolSpawn,
				Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "bg-slow", Mode: contract.SpawnModeNotify}),
			}), nil
		case strings.Contains(user, "stop-me"):
			close(parentHeld)
			<-ctx.Done()
			return nil, ctx.Err()
		case strings.Contains(user, "bg-slow"):
			select {
			case <-releaseChild:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return testkit.Text("bg-done"), nil
		default:
			return testkit.Text("ok"), nil
		}
	}, nil)

	parent := r.create(t.TempDir())
	if status, _ := r.prompt(parent.ID, contract.Prompt{Text: "stop-me"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	<-parentHeld
	if code := r.stop(parent.ID); code/100 != 2 {
		t.Fatalf("stop = %d", code)
	}
	eventually(t, "parent canceled", func() bool { return r.runsEnded(parent.ID, core.RunStatusCanceled) == 1 })
	if got := r.metadata(parent.ID)[contract.SessionHumanStopped]; got != "true" {
		t.Fatalf("human_stopped metadata = %q, want true", got)
	}

	close(releaseChild)
	tr, _ := r.findToolResult(parent.ID, "sn-stop")
	childID := tr.Metadata[contract.MetaSessionID]
	eventually(t, "bg child done", func() bool { return r.runsEnded(childID, core.RunStatusCompleted) == 1 })
	time.Sleep(80 * time.Millisecond)
	if got := r.runsEnded(parent.ID, core.RunStatusCompleted); got != 0 {
		t.Fatalf("human-stopped parent auto-woke %d times, want 0", got)
	}

	// Human prompt clears persisted human_stopped mark.
	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "resume-by-human"}); status != http.StatusAccepted {
		t.Fatalf("resume prompt = %d %s", status, code)
	}
	eventually(t, "parent resumed", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) >= 1 })
	if got := r.metadata(parent.ID)[contract.SessionHumanStopped]; got != "" {
		t.Fatalf("human_stopped after human prompt = %q, want cleared", got)
	}
}

func TestSpawnWaitCancelPreservesSessionIDAndAbortsChild(t *testing.T) {
	t.Parallel()
	childStarted := make(chan struct{})
	r, _ := newFuncRig(t, func(ctx context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := testkit.UserText(req)
		if strings.Contains(user, "wait-forever") {
			close(childStarted)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		if len(testkit.ToolResults(req)) == 0 {
			return testkit.ToolCalls(models.ToolCall{
				ID:        "sw-cancel",
				ToolID:    contract.ToolSpawn,
				Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "wait-forever"}),
			}), nil
		}
		return testkit.Text("done"), nil
	}, nil)

	parent := r.create(t.TempDir())
	if status, _ := r.prompt(parent.ID, contract.Prompt{Text: "go"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	<-childStarted
	if code := r.stop(parent.ID); code/100 != 2 {
		t.Fatalf("stop = %d", code)
	}
	eventually(t, "parent canceled", func() bool { return r.runsEnded(parent.ID, core.RunStatusCanceled) == 1 })
	tr, _ := r.findToolResult(parent.ID, "sw-cancel")
	if tr == nil || tr.Status != models.ToolResultStatusCanceled || tr.Metadata[contract.MetaSessionID] == "" {
		t.Fatalf("canceled spawn result = %+v", tr)
	}
	childID := tr.Metadata[contract.MetaSessionID]
	eventually(t, "child aborted", func() bool { return r.runsEnded(childID, core.RunStatusCanceled) == 1 })
}

func TestSpawnGuardrailsCascadeDeleteAndPagination(t *testing.T) {
	t.Parallel()
	childRunning := make(chan struct{})
	r, _ := newFuncRig(t, func(ctx context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := testkit.UserText(req)
		results := testkit.ToolResults(req)
		switch {
		case strings.Contains(user, "running-bg"):
			close(childRunning)
			<-ctx.Done()
			return nil, ctx.Err()
		case strings.Contains(user, "make-helpers") && len(results) == 0:
			return testkit.ToolCalls(
				models.ToolCall{ID: "h1", ToolID: contract.ToolSpawn, Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "running-bg", Mode: contract.SpawnModeNotify})},
				models.ToolCall{ID: "h2", ToolID: contract.ToolSpawn, Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "later", After: "10m"})},
			), nil
		default:
			return testkit.Text("ok"), nil
		}
	}, nil)

	// Reserved orchestration metadata keys must be rejected on POST /sessions.
	for _, key := range []string{contract.SessionCollabGroup, contract.SessionSpawnMode, contract.SessionSpawnDepth, contract.SessionHumanStopped} {
		code := r.do(http.MethodPost, contract.RouteSessions, contract.NewSession{Metadata: map[string]string{key: "x"}}, nil)
		if code != http.StatusBadRequest {
			t.Fatalf("create with reserved key %q = %d, want 400", key, code)
		}
	}

	ws := t.TempDir()
	s1 := r.create(ws)
	parent := r.create(ws)
	if status, _ := r.prompt(parent.ID, contract.Prompt{Text: "make-helpers"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	eventually(t, "parent done", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })
	<-childRunning
	trH1, _ := r.findToolResult(parent.ID, "h1")
	helperID := trH1.Metadata[contract.MetaSessionID]

	// Pagination skips hidden helpers across pages.
	var page contract.SessionList
	if code := r.do(http.MethodGet, contract.RouteSessions+"?limit=2", nil, &page); code != http.StatusOK {
		t.Fatalf("paginated list = %d", code)
	}
	if len(page.Sessions) != 2 {
		t.Fatalf("paginated top-level sessions = %d (%+v), want 2", len(page.Sessions), page.Sessions)
	}

	// Human fork (mid-run at entry 1) strips orchestration lineage metadata.
	var forked contract.SessionInfo
	if code := r.do(http.MethodPost, path(contract.RouteFork, helperID), contract.Fork{At: 1}, &forked); code != http.StatusCreated {
		t.Fatalf("fork helper = %d", code)
	}
	if forked.SpawnMode != "" || forked.CollabGroup != "" || forked.Parent != "" {
		t.Fatalf("human fork leaked orchestration metadata: %+v", forked)
	}

	// Cascade delete removes running helper and notify schedule owned by parent.
	if code := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, parent.ID), nil, nil); code/100 != 2 {
		t.Fatalf("delete parent = %d", code)
	}
	if _, err := r.h.Runner().Record(t.Context(), helperID); !isNotFound(err) {
		t.Fatalf("helper %s still exists after parent delete: err=%v", helperID, err)
	}
	if n := r.h.activeSchedules(); n != 0 {
		t.Fatalf("active schedules after parent delete = %d, want 0", n)
	}
	_ = s1

	// Wait for the deleted helper's async watcher to release its spawn slot
	// before asserting the full concurrent cap.
	eventually(t, "deleted helper spawn slot released", func() bool {
		return r.h.orch.activeSpawnSlots() == 0
	})

	// Fail-fast concurrent spawn cap rejects excess spawns.
	for range maxConcurrentSpawns {
		if !r.h.orch.acquireSpawnSlot() {
			t.Fatal("failed to acquire initial spawn slot")
		}
	}
	defer func() {
		for range maxConcurrentSpawns {
			r.h.orch.releaseSpawnSlot()
		}
	}()
	res, err := r.h.runSpawn(t.Context(), models.ToolUse{
		SessionID: models.SessionID(s1.ID),
		Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "overflow"}),
	}, nil)
	if err != nil || res.Status != models.ToolResultStatusFailed || !strings.Contains(res.SafeError, fmt.Sprintf("(%d)", maxConcurrentSpawns)) {
		t.Fatalf("expected fail-fast slot rejection, got %+v err=%v", res, err)
	}
}

func TestNoSubagentsSessionOmitsSpawnSendAndPeekTools(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	seenTools := map[string][]string{}
	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := testkit.UserText(req)
		key := ""
		for _, candidate := range []string{"fork-no-sub", "no-sub", "with-sub"} {
			if strings.Contains(user, candidate) {
				key = candidate
				break
			}
		}
		mu.Lock()
		if key != "" {
			seenTools[key] = toolNames(req.Tools)
		}
		mu.Unlock()
		return testkit.Text("ok"), nil
	}, nil)

	ws := t.TempDir()
	var disabled contract.SessionInfo
	if code := r.do(http.MethodPost, contract.RouteSessions, contract.NewSession{Workspace: ws, NoSubagents: true}, &disabled); code != http.StatusCreated {
		t.Fatalf("create disabled session = %d", code)
	}
	if !disabled.NoSubagents {
		t.Fatalf("SessionInfo.NoSubagents = false, want true: %+v", disabled)
	}
	enabled := r.create(ws)
	if enabled.NoSubagents {
		t.Fatalf("default SessionInfo.NoSubagents = true, want false: %+v", enabled)
	}
	if code := r.do(http.MethodPost, contract.RouteSessions, contract.NewSession{Metadata: map[string]string{contract.SessionNoSubagents: "true"}}, nil); code != http.StatusBadRequest {
		t.Fatalf("create with reserved no_subagents key = %d, want 400", code)
	}

	if status, _ := r.prompt(disabled.ID, contract.Prompt{Text: "no-sub"}); status != http.StatusAccepted {
		t.Fatalf("prompt disabled = %d", status)
	}
	if status, _ := r.prompt(enabled.ID, contract.Prompt{Text: "with-sub"}); status != http.StatusAccepted {
		t.Fatalf("prompt enabled = %d", status)
	}
	eventually(t, "both runs done", func() bool {
		return r.runsEnded(disabled.ID, core.RunStatusCompleted) == 1 && r.runsEnded(enabled.ID, core.RunStatusCompleted) == 1
	})

	var forked contract.SessionInfo
	if code := r.do(http.MethodPost, path(contract.RouteFork, enabled.ID), contract.Fork{NoSubagents: true}, &forked); code != http.StatusCreated {
		t.Fatalf("fork with no_subagents = %d", code)
	}
	if !forked.NoSubagents {
		t.Fatalf("forked.NoSubagents = false, want true")
	}
	if status, _ := r.prompt(forked.ID, contract.Prompt{Text: "fork-no-sub"}); status != http.StatusAccepted {
		t.Fatalf("prompt forked = %d", status)
	}
	eventually(t, "fork run done", func() bool { return r.runsEnded(forked.ID, core.RunStatusCompleted) == 2 })

	subagentTools := []string{contract.ToolSpawn, contract.ToolSend, contract.ToolPeek}
	mu.Lock()
	defer mu.Unlock()
	for _, key := range []string{"no-sub", "fork-no-sub"} {
		tools, ok := seenTools[key]
		if !ok {
			t.Fatalf("did not observe model request for %s", key)
		}
		for _, tool := range subagentTools {
			if slices.Contains(tools, tool) {
				t.Errorf("%s offered %s: %v", key, tool, tools)
			}
		}
	}
	for _, tool := range subagentTools {
		if !slices.Contains(seenTools["with-sub"], tool) {
			t.Errorf("with-sub missing %s: %v", tool, seenTools["with-sub"])
		}
	}

	res, err := r.h.runSpawn(t.Context(), models.ToolUse{
		SessionID: models.SessionID(disabled.ID),
		Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "nope"}),
	}, nil)
	if err != nil || res.Status != models.ToolResultStatusFailed {
		t.Fatalf("disabled runSpawn = (%+v, %v), want failed", res, err)
	}
	res, err = r.h.runSend(t.Context(), models.ToolUse{
		SessionID: models.SessionID(disabled.ID),
		Arguments: sendCallJSON(t, contract.SendArgs{To: enabled.ID, Message: "nope"}),
	}, nil)
	if err != nil || res.Status != models.ToolResultStatusFailed {
		t.Fatalf("disabled runSend = (%+v, %v), want failed", res, err)
	}
	res, err = r.h.runPeek(t.Context(), models.ToolUse{
		SessionID: models.SessionID(disabled.ID),
		Arguments: json.RawMessage(fmt.Sprintf(`{"session_id":%q}`, enabled.ID)),
	}, nil)
	if err != nil || res.Status != models.ToolResultStatusFailed || !strings.Contains(res.SafeError, "disabled") {
		t.Fatalf("disabled runPeek = (%+v, %v), want failed as disabled", res, err)
	}
}

func TestSpawnOutputModesAndDiscipline(t *testing.T) {
	var mu sync.Mutex
	childPrompts := map[string]string{}
	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := testkit.UserText(req)
		results := testkit.ToolResults(req)
		switch {
		case strings.Contains(user, "run-all-modes") && len(results) == 0:
			return testkit.ToolCalls(
				models.ToolCall{ID: "m-fmt", ToolID: contract.ToolSpawn, Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "task-fmt", Output: `JSON: {"ok": true}`})},
				models.ToolCall{ID: "m-none", ToolID: contract.ToolSpawn, Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "task-none", Output: "NONE"})},
				models.ToolCall{ID: "m-def", ToolID: contract.ToolSpawn, Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "task-def"})},
				models.ToolCall{ID: "m-notify-none", ToolID: contract.ToolSpawn, Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "task-bg-none", Mode: contract.SpawnModeNotify, Output: contract.SpawnOutputNone})},
			), nil
		case strings.Contains(user, "task-fmt"):
			mu.Lock()
			childPrompts["fmt"] = user
			mu.Unlock()
			return testkit.Text(`{"ok": true}`), nil
		case strings.Contains(user, "task-none"):
			mu.Lock()
			childPrompts["none"] = user
			mu.Unlock()
			return testkit.Text("VERBOSE_SECRET_MUST_NOT_REACH_PARENT"), nil
		case strings.Contains(user, "task-def"):
			mu.Lock()
			childPrompts["def"] = user
			mu.Unlock()
			return testkit.Text("concise-answer"), nil
		case strings.Contains(user, "task-bg-none"):
			mu.Lock()
			childPrompts["bg-none"] = user
			mu.Unlock()
			return testkit.Text("BG_VERBOSE_MUST_NOT_REACH_PARENT"), nil
		default:
			return testkit.Text("parent-done"), nil
		}
	}, nil)

	parent := r.create(t.TempDir())
	if status, _ := r.prompt(parent.ID, contract.Prompt{Text: "run-all-modes"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	var callbackText string
	eventually(t, "notify callback delivered and runs settled", func() bool {
		if r.h.Runner().ActiveRuns() != 0 || r.runsEnded(parent.ID, core.RunStatusCompleted) < 1 {
			return false
		}
		for _, ev := range r.storedOf(parent.ID) {
			if mc, ok := ev.(core.MessageCommitted); ok && mc.Message.Role == models.RoleUser {
				if txt := models.TextOf(mc.Message); strings.Contains(txt, "[spawn_callback") {
					callbackText = txt
					return true
				}
			}
		}
		return false
	})

	_, fmtText := r.findToolResult(parent.ID, "m-fmt")
	if fmtText != `{"ok": true}` {
		t.Errorf("formatted result = %q, want JSON body", fmtText)
	}
	_, noneText := r.findToolResult(parent.ID, "m-none")
	if strings.Contains(noneText, "VERBOSE_SECRET_MUST_NOT_REACH_PARENT") || !strings.HasPrefix(noneText, "Completed (session ") {
		t.Errorf("output='none' wait result = %q, want completion status only", noneText)
	}
	r.wantSpawnReport(parent.ID, "m-def", "concise-answer")
	if strings.Contains(callbackText, "BG_VERBOSE_MUST_NOT_REACH_PARENT") || !strings.HasSuffix(strings.TrimSpace(callbackText), "completed") {
		t.Errorf("notify output='none' leaked body: %q", callbackText)
	}

	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(childPrompts["fmt"], "required format") || !strings.Contains(childPrompts["fmt"], `JSON: {"ok": true}`) {
		t.Errorf("fmt child missing format rule: %q", childPrompts["fmt"])
	}
	if !strings.Contains(childPrompts["none"], "finish silently") || !strings.Contains(childPrompts["none"], "do not call update_session") {
		t.Errorf("none child missing silent rule: %q", childPrompts["none"])
	}
	if !strings.Contains(childPrompts["def"], "one concise final reply") || !strings.Contains(childPrompts["def"], "Do not write narration") {
		t.Errorf("default child missing concise discipline: %q", childPrompts["def"])
	}
	if detach := spawnDisciplineLine(contract.SpawnModeDetach, ""); strings.Contains(detach, "update_session") {
		t.Errorf("detach discipline should not forbid update_session: %q", detach)
	}
}

func TestSpawnOutputNoneStillSurfacesFailure(t *testing.T) {
	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := testkit.UserText(req)
		results := testkit.ToolResults(req)
		switch {
		case strings.Contains(user, "task-fail-none"):
			return testkit.Script{}, models.ErrorOf(models.CodeModelFailure, "boom-reason")
		case strings.Contains(user, "run-fail-none") && len(results) == 0:
			return testkit.ToolCalls(
				models.ToolCall{ID: "m-fail", ToolID: contract.ToolSpawn, Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "task-fail-none", Output: contract.SpawnOutputNone})},
			), nil
		default:
			return testkit.Text("parent-done"), nil
		}
	}, nil)

	parent := r.create(t.TempDir())
	if status, _ := r.prompt(parent.ID, contract.Prompt{Text: "run-fail-none"}); status != http.StatusAccepted {
		t.Fatalf("fail-none prompt = %d", status)
	}
	eventually(t, "fail-none done", func() bool {
		return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 && r.h.Runner().ActiveRuns() == 0
	})
	failTR, failText := r.findToolResult(parent.ID, "m-fail")
	if failTR == nil || failTR.Status != models.ToolResultStatusFailed || !strings.Contains(failText, "ended with failed") {
		t.Errorf("failed output='none' = (%+v, %q), want failure message", failTR, failText)
	}
}

// The caller names the model and the effort of a spawned Session, and keeps
// its own by naming none. A model that is not offered starts nothing, and the
// refusal says which are.
func TestTheCallerDecidesTheModelOfASpawn(t *testing.T) {
	t.Parallel()
	r, _ := newFuncRig(t, func(_ context.Context, _ models.ModelRequest) (testkit.Script, error) {
		return testkit.Text("done"), nil
	}, nil)
	parent := r.create(t.TempDir())
	spawn := func(args contract.SpawnArgs) models.ToolResult {
		t.Helper()
		res, err := r.h.runSpawn(t.Context(), models.ToolUse{SessionID: models.SessionID(parent.ID), Arguments: spawnCallJSON(t, args)}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	for _, tc := range []struct{ named, want string }{{"", "anthropic/claude-haiku-5-5"}, {"anthropic/claude-sonnet-5-5", "anthropic/claude-sonnet-5-5"}} {
		res := spawn(contract.SpawnArgs{Prompt: "x", Model: tc.named})
		if res.Status != models.ToolResultStatusOK || res.Metadata[contract.MetaChildModel] != tc.want {
			t.Errorf("model %q: %+v, want it on %s", tc.named, res, tc.want)
		}
	}
	before := len(r.listAll().Sessions)
	res := spawn(contract.SpawnArgs{Prompt: "x", Model: "nobody/nothing"})
	if res.Status != models.ToolResultStatusFailed || !strings.Contains(res.SafeError, "anthropic/claude-sonnet-5-5") || !strings.Contains(res.SafeError, "Set model to your own, anthropic/claude-haiku-5-5") {
		t.Errorf("a model that is not offered: %+v", res)
	}
	if after := len(r.listAll().Sessions); after != before {
		t.Errorf("%d Sessions after the refusal, want %d", after, before)
	}
}
