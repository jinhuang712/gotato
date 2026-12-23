package harness

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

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
	testkit.Eventually(t, "prefix completes", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })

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
	testkit.Eventually(t, "suppress completes", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })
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
