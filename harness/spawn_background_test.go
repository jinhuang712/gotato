package harness

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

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
	testkit.Eventually(t, "parent done", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })
	tr, _ := r.findToolResult(parent.ID, "sd1")
	if tr == nil {
		t.Fatal("missing detach spawn tool result")
	}
	childID := tr.Metadata[contract.MetaSessionID]
	testkit.Eventually(t, "detach child done", func() bool {
		return r.runsEnded(childID, core.RunStatusCompleted) == 1 && r.h.Runner().ActiveRuns() == 0
	})

	// Detached session appears in default top-level list and survives parent deletion.
	info := r.session(childID)
	if info.SpawnMode != contract.SpawnModeDetach || info.CollabGroup == "" {
		t.Fatalf("detached session info = %+v", info)
	}
	testkit.Eventually(t, "parent settled", func() bool { return !r.session(parent.ID).Running })
	if code := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, parent.ID), nil, nil); code/100 != 2 {
		t.Fatalf("delete parent = %d", code)
	}
	_ = r.session(childID)

	// Human prompt on detached session resets spawn_depth so it can spawn its own helpers.
	if status, code := r.prompt(childID, contract.Prompt{Text: "human-now-spawn"}); status != http.StatusAccepted {
		t.Fatalf("human prompt on detached = %d %s", status, code)
	}
	testkit.Eventually(t, "detached human turn done", func() bool { return r.runsEnded(childID, core.RunStatusCompleted) == 2 })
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
	testkit.Eventually(t, "parent initial run done", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })
	tr, _ := r.findToolResult(parent.ID, "sn1")
	childID := tr.Metadata[contract.MetaSessionID]

	close(releaseChild)
	testkit.Eventually(t, "parent woken by callback", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 2 })
	testkit.Eventually(t, "child marked notified", func() bool { return r.metadata(childID)[contract.SessionNotified] == "true" })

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
	testkit.Eventually(t, "parent canceled", func() bool { return r.runsEnded(parent.ID, core.RunStatusCanceled) == 1 })
	if got := r.metadata(parent.ID)[contract.SessionHumanStopped]; got != "true" {
		t.Fatalf("human_stopped metadata = %q, want true", got)
	}

	close(releaseChild)
	tr, _ := r.findToolResult(parent.ID, "sn-stop")
	childID := tr.Metadata[contract.MetaSessionID]
	testkit.Eventually(t, "bg child done", func() bool { return r.runsEnded(childID, core.RunStatusCompleted) == 1 })
	time.Sleep(80 * time.Millisecond)
	if got := r.runsEnded(parent.ID, core.RunStatusCompleted); got != 0 {
		t.Fatalf("human-stopped parent auto-woke %d times, want 0", got)
	}

	// Human prompt clears persisted human_stopped mark.
	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "resume-by-human"}); status != http.StatusAccepted {
		t.Fatalf("resume prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "parent resumed", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) >= 1 })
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
	testkit.Eventually(t, "parent canceled", func() bool { return r.runsEnded(parent.ID, core.RunStatusCanceled) == 1 })
	tr, _ := r.findToolResult(parent.ID, "sw-cancel")
	if tr == nil || tr.Status != models.ToolResultStatusCanceled || tr.Metadata[contract.MetaSessionID] == "" {
		t.Fatalf("canceled spawn result = %+v", tr)
	}
	childID := tr.Metadata[contract.MetaSessionID]
	testkit.Eventually(t, "child aborted", func() bool { return r.runsEnded(childID, core.RunStatusCanceled) == 1 })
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
				spawnOf(t, "h1", contract.SpawnArgs{Prompt: "running-bg", Mode: contract.SpawnModeNotify}),
				spawnOf(t, "h2", contract.SpawnArgs{Prompt: "later", After: "10m"}),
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
	testkit.Eventually(t, "parent done", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })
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
	if n := r.h.sched.activeCount(); n != 0 {
		t.Fatalf("active schedules after parent delete = %d, want 0", n)
	}
	_ = s1

	// Wait for the deleted helper's async watcher to release its spawn slot
	// before asserting the full concurrent cap.
	testkit.Eventually(t, "deleted helper spawn slot released", func() bool {
		return r.h.slots.inUse() == 0
	})

	// Fail-fast concurrent spawn cap rejects excess spawns.
	for range maxConcurrentSpawns {
		if !r.h.slots.take() {
			t.Fatal("failed to acquire initial spawn slot")
		}
	}
	defer func() {
		for range maxConcurrentSpawns {
			r.h.releaseSlot()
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

// A spawn whose Run does not start leaves no Session behind, in any mode.
func TestASpawnThatCannotStartLeavesNoSession(t *testing.T) {
	t.Parallel()
	d := newDetachRig(t, func(c *testConfig) {
		c.Registry = pinsWith(func(models.SessionID, string) (func(), error) {
			return nil, models.ErrorOf(models.CodeInvalidState, "no pin")
		})
	})
	parent := d.create(t.TempDir()).ID
	for _, mode := range []string{contract.SpawnModeWait, contract.SpawnModeNotify, contract.SpawnModeDetach} {
		res, err := d.h.runSpawn(t.Context(), models.ToolUse{
			SessionID: models.SessionID(parent), Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "quick", Mode: mode}),
		}, nil)
		if err != nil || res.Status != models.ToolResultStatusFailed {
			t.Fatalf("spawn in mode %s = %+v, %v, want a failure", mode, res, err)
		}
		if got := len(d.listAll().Sessions); got != 1 {
			t.Errorf("after a spawn in mode %s there are %d Sessions, want the parent alone", mode, got)
		}
	}
}
