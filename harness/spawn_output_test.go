package harness

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

func TestSpawnOutputModesAndDiscipline(t *testing.T) {
	var mu sync.Mutex
	childPrompts := map[string]string{}
	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := testkit.UserText(req)
		results := testkit.ToolResults(req)
		switch {
		case strings.Contains(user, "run-all-modes") && len(results) == 0:
			return testkit.ToolCalls(
				spawnOf(t, "m-fmt", contract.SpawnArgs{Prompt: "task-fmt", Output: `JSON: {"ok": true}`}),
				spawnOf(t, "m-none", contract.SpawnArgs{Prompt: "task-none", Output: "NONE"}),
				spawnOf(t, "m-def", contract.SpawnArgs{Prompt: "task-def"}),
				spawnOf(t, "m-notify-none", contract.SpawnArgs{Prompt: "task-bg-none", Mode: contract.SpawnModeNotify, Output: contract.SpawnOutputNone}),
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
	testkit.Eventually(t, "notify callback delivered and runs settled", func() bool {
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
				spawnOf(t, "m-fail", contract.SpawnArgs{Prompt: "task-fail-none", Output: contract.SpawnOutputNone}),
			), nil
		default:
			return testkit.Text("parent-done"), nil
		}
	}, nil)

	parent := r.create(t.TempDir())
	if status, _ := r.prompt(parent.ID, contract.Prompt{Text: "run-fail-none"}); status != http.StatusAccepted {
		t.Fatalf("fail-none prompt = %d", status)
	}
	testkit.Eventually(t, "fail-none done", func() bool {
		return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 && r.h.Runner().ActiveRuns() == 0
	})
	failTR, failText := r.findToolResult(parent.ID, "m-fail")
	if failTR == nil || failTR.Status != models.ToolResultStatusFailed || !strings.Contains(failText, "ended with failed") {
		t.Errorf("failed output='none' = (%+v, %q), want failure message", failTR, failText)
	}
}
