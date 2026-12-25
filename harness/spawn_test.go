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
	"github.com/jinhuang712/gotato/harness/internal/offertest"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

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
				spawnOf(t, "sp1", contract.SpawnArgs{Prompt: "worker-alpha"}),
				spawnOf(t, "sp2", contract.SpawnArgs{Prompt: "worker-beta"}),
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
	testkit.Eventually(t, "parent completion", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })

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
	case <-time.After(testkit.HangLimit):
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
	testkit.Eventually(t, "seed complete", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })

	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "fork-now"}); status != http.StatusAccepted {
		t.Fatalf("fork prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "fork complete", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 2 })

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

func TestNoSubagentsSessionOmitsSpawnSendAndPeekTools(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	seen := map[string]models.ModelRequest{}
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
			seen[key] = req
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
	testkit.Eventually(t, "both runs done", func() bool {
		return r.runsEnded(disabled.ID, core.RunStatusCompleted) == 1 && r.runsEnded(enabled.ID, core.RunStatusCompleted) == 1
	})

	var forked contract.SessionInfo
	if code := r.do(http.MethodPost, path(contract.RouteFork, enabled.ID), contract.Fork{NoSubagents: true}, &forked); code != http.StatusCreated {
		t.Fatalf("fork with no_subagents = %d", code)
	}
	if !forked.NoSubagents {
		t.Fatal("forked.NoSubagents = false, want true")
	}
	if status, _ := r.prompt(forked.ID, contract.Prompt{Text: "fork-no-sub"}); status != http.StatusAccepted {
		t.Fatalf("prompt forked = %d", status)
	}
	testkit.Eventually(t, "fork run done", func() bool { return r.runsEnded(forked.ID, core.RunStatusCompleted) == 2 })

	mu.Lock()
	defer mu.Unlock()
	for key, offered := range map[string]bool{"no-sub": false, "fork-no-sub": false, "with-sub": true} {
		req, ok := seen[key]
		if !ok {
			t.Fatalf("did not observe model request for %s", key)
		}
		for _, tool := range subagentTools {
			if hasTool(req.Tools, tool) {
				t.Errorf("%s declares %s, which runs behind call: %v", key, tool, toolNames(req.Tools))
			}
			if got := offertest.Told(req)[tool] != ""; got != offered {
				t.Errorf("%s is told of %s: %v, want %v", key, tool, got, offered)
			}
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
	offered, own := "anthropic/claude-sonnet-5-5", "Set model to your own, anthropic/claude-haiku-5-5"
	if res.Status != models.ToolResultStatusFailed || !strings.Contains(res.SafeError, offered) || !strings.Contains(res.SafeError, own) {
		t.Errorf("a model that is not offered: %+v", res)
	}
	if after := len(r.listAll().Sessions); after != before {
		t.Errorf("%d Sessions after the refusal, want %d", after, before)
	}
}
