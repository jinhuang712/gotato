package harness

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

func lastRunEnded(r *rig, id string) (core.RunEnded, bool) {
	var found core.RunEnded
	ok := false
	for _, ev := range r.storedOf(id) {
		if ended, match := ev.(core.RunEnded); match {
			found, ok = ended, true
		}
	}
	return found, ok
}

func TestRejectedLoopGuardStopsRepeatedMalformedToolCalls(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	model := testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) {
		n := calls.Add(1)
		return testkit.ToolCalls(models.ToolCall{
			ID:        models.ToolCallID(fmt.Sprintf("call-%d", n)),
			ToolID:    contract.ToolRead,
			Arguments: []byte(`{"path": `), // truncated invalid JSON
		}), nil
	})

	r := newRig(t, nil, func(c *testConfig) {
		c.NewModel = func(string, string) (models.Model, error) { return model, nil }
	})
	sess := r.create(t.TempDir())
	if status, code := r.prompt(sess.ID, contract.Prompt{Text: "read it"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d (%s), want 202", status, code)
	}
	testkit.Eventually(t, "run ends on repeated rejected tool calls", func() bool {
		_, ok := lastRunEnded(r, sess.ID)
		return ok
	})
	ended, _ := lastRunEnded(r, sess.ID)
	if ended.Status != core.RunStatusFailed {
		t.Fatalf("status = %s, want %s", ended.Status, core.RunStatusFailed)
	}
	if ended.Cause != models.CodeLimitExceeded {
		t.Fatalf("cause = %s, want %s", ended.Cause, models.CodeLimitExceeded)
	}
	if got := calls.Load(); got != maxRepeatedRejectedBatches {
		t.Fatalf("model calls = %d, want %d", got, maxRepeatedRejectedBatches)
	}
}

func TestRejectedLoopGuardAllowsSelfCorrection(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	model := testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) {
		n := calls.Add(1)
		switch {
		case n < maxRepeatedRejectedBatches:
			return testkit.ToolCalls(models.ToolCall{
				ID:        models.ToolCallID(fmt.Sprintf("bad-%d", n)),
				ToolID:    "nonexistent_tool",
				Arguments: []byte(`{"k":1}`),
			}), nil
		case n == maxRepeatedRejectedBatches:
			return testkit.ToolCalls(models.ToolCall{
				ID:        models.ToolCallID(fmt.Sprintf("bad-%d", n)),
				ToolID:    "nonexistent_tool",
				Arguments: []byte(`{"k":2}`),
			}), nil
		default:
			return testkit.Text("recovered cleanly"), nil
		}
	})

	r := newRig(t, nil, func(c *testConfig) {
		c.NewModel = func(string, string) (models.Model, error) { return model, nil }
	})
	sess := r.create(t.TempDir())
	if status, code := r.prompt(sess.ID, contract.Prompt{Text: "recover"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d (%s), want 202", status, code)
	}
	testkit.Eventually(t, "run completes after self-correction", func() bool {
		_, ok := lastRunEnded(r, sess.ID)
		return ok
	})
	ended, _ := lastRunEnded(r, sess.ID)
	if ended.Status != core.RunStatusCompleted {
		t.Fatalf("status = %s (cause=%s), want %s", ended.Status, ended.Cause, core.RunStatusCompleted)
	}
}

func TestRejectedLoopGuardDoesNotTripOnExecutedToolFailures(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	failTool := testkit.MustTool("always_fail", "always fails at execution", models.ToolEffectRead, func(_ context.Context, _ struct{}) (string, error) {
		return "", fmt.Errorf("transient failure")
	})
	model := testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) {
		n := calls.Add(1)
		if n <= maxRepeatedRejectedBatches+2 {
			return testkit.ToolCalls(models.ToolCall{
				ID:        models.ToolCallID(fmt.Sprintf("exec-%d", n)),
				ToolID:    "always_fail",
				Arguments: []byte(`{}`),
			}), nil
		}
		return testkit.Text("done polling"), nil
	})

	r := newRig(t, nil, func(c *testConfig) {
		c.Tools = append(c.Tools, failTool)
		c.NewModel = func(string, string) (models.Model, error) { return model, nil }
	})
	sess := r.create(t.TempDir())
	if status, code := r.prompt(sess.ID, contract.Prompt{Text: "poll"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d (%s), want 202", status, code)
	}
	testkit.Eventually(t, "run completes despite repeated executed tool failures", func() bool {
		_, ok := lastRunEnded(r, sess.ID)
		return ok
	})
	ended, _ := lastRunEnded(r, sess.ID)
	if ended.Status != core.RunStatusCompleted {
		t.Fatalf("status = %s (cause=%s), want completed", ended.Status, ended.Cause)
	}
}

func TestConsecutiveRejectedBatchesUnitCases(t *testing.T) {
	t.Parallel()
	const runID = models.RunID("run-1")
	rejectedTurn := func(id, toolID, args string, code models.ErrorCode) []models.Message {
		cid := models.ToolCallID(id)
		return []models.Message{
			{RunID: runID, Role: models.RoleAssistant, ToolCalls: []models.ToolCall{{ID: cid, ToolID: toolID, Arguments: []byte(args)}}},
			{RunID: runID, Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: cid, Status: models.ToolResultStatusFailed, Code: code, Executed: false}},
		}
	}

	var msgs []models.Message
	msgs = append(msgs, rejectedTurn("c1", "edit", `{"a":1, "b":2}`, models.CodeToolArgumentFailure)...)
	msgs = append(msgs, rejectedTurn("c2", "edit", `{"b":2,"a":1}`, models.CodeToolArgumentFailure)...)
	if got := consecutiveRejectedBatches(msgs, runID); got != 2 {
		t.Fatalf("canonical JSON streak = %d, want 2", got)
	}

	msgsWithUser := append([]models.Message{}, rejectedTurn("c1", "edit", `{bad`, models.CodeToolArgumentFailure)...)
	msgsWithUser = append(msgsWithUser, models.Message{RunID: runID, Role: models.RoleUser})
	msgsWithUser = append(msgsWithUser, rejectedTurn("c2", "edit", `{bad`, models.CodeToolArgumentFailure)...)
	if got := consecutiveRejectedBatches(msgsWithUser, runID); got != 1 {
		t.Fatalf("streak across user steer = %d, want 1", got)
	}

	msgsWithOffer := append([]models.Message{}, rejectedTurn("c1", "x", `{}`, models.CodeToolResolutionFailure)...)
	msgsWithOffer = append(msgsWithOffer, models.Message{RunID: runID, Role: models.RoleNotice, Notice: &models.NoticeInfo{Kind: "tools_offered"}})
	msgsWithOffer = append(msgsWithOffer, rejectedTurn("c2", "x", `{}`, models.CodeToolResolutionFailure)...)
	if got := consecutiveRejectedBatches(msgsWithOffer, runID); got != 1 {
		t.Fatalf("streak across tools_offered = %d, want 1", got)
	}

	mixed := []models.Message{
		{RunID: runID, Role: models.RoleAssistant, ToolCalls: []models.ToolCall{
			{ID: "m1", ToolID: "ok", Arguments: []byte(`{}`)},
			{ID: "m2", ToolID: "bad", Arguments: []byte(`{`)},
		}},
		{RunID: runID, Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: "m1", Status: models.ToolResultStatusOK, Executed: true}},
		{RunID: runID, Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: "m2", Status: models.ToolResultStatusFailed, Code: models.CodeToolArgumentFailure, Executed: false}},
	}
	if got := consecutiveRejectedBatches(mixed, runID); got != 0 {
		t.Fatalf("mixed batch streak = %d, want 0", got)
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if got := consecutiveRejectedBatches(msgs, runID); got != 2 {
				t.Errorf("concurrent streak = %d, want 2", got)
			}
		})
	}
	wg.Wait()
}

func TestRejectedLoopGuardIsolatedAcrossConcurrentSessions(t *testing.T) {
	t.Parallel()
	var calls sync.Map
	model := testkit.NewFuncModel(func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		isLoop := false
		for _, m := range req.Messages {
			if m.Role == models.RoleUser && strings.Contains(models.TextOf(m), "loop-session") {
				isLoop = true
				break
			}
		}
		key := "ok"
		if isLoop {
			key = "loop"
		}
		v, _ := calls.LoadOrStore(key, new(atomic.Int32))
		n := v.(*atomic.Int32).Add(1)
		if isLoop {
			return testkit.ToolCalls(models.ToolCall{
				ID:        models.ToolCallID(fmt.Sprintf("loop-%d", n)),
				ToolID:    contract.ToolRead,
				Arguments: []byte(`{"path": `),
			}), nil
		}
		if n < 3 {
			return testkit.ToolCalls(models.ToolCall{
				ID:        models.ToolCallID(fmt.Sprintf("ok-%d", n)),
				ToolID:    "missing_once",
				Arguments: []byte(`{}`),
			}), nil
		}
		return testkit.Text("ok-session done"), nil
	})

	r := newRig(t, nil, func(c *testConfig) {
		c.NewModel = func(string, string) (models.Model, error) { return model, nil }
	})
	loopSess := r.create(t.TempDir())
	okSess := r.create(t.TempDir())
	if status, code := r.prompt(loopSess.ID, contract.Prompt{Text: "loop-session"}); status != http.StatusAccepted {
		t.Fatalf("loop prompt = %d (%s)", status, code)
	}
	if status, code := r.prompt(okSess.ID, contract.Prompt{Text: "ok-session"}); status != http.StatusAccepted {
		t.Fatalf("ok prompt = %d (%s)", status, code)
	}
	testkit.Eventually(t, "both concurrent sessions end", func() bool {
		_, ok1 := lastRunEnded(r, loopSess.ID)
		_, ok2 := lastRunEnded(r, okSess.ID)
		return ok1 && ok2
	})
	endedLoop, _ := lastRunEnded(r, loopSess.ID)
	endedOK, _ := lastRunEnded(r, okSess.ID)
	if endedLoop.Status != core.RunStatusFailed || endedLoop.Cause != models.CodeLimitExceeded {
		t.Fatalf("loop session ended = %+v, want failed/limit_exceeded", endedLoop)
	}
	if endedOK.Status != core.RunStatusCompleted {
		t.Fatalf("ok session ended = %+v, want completed", endedOK)
	}
}
