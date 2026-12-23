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

// measureSharedPrefix is how many bytes of the first request of a fresh child
// are those of its parent's, and their share of it.
func measureSharedPrefix(t *testing.T) (sharedBytes int, pct float64) {
	t.Helper()
	parent, child := firstRequests(t)
	checkOnePrefix(t, parent, child)
	toolsJSON, err := json.Marshal(child.Tools)
	if err != nil {
		t.Fatalf("marshal tools: %v", err)
	}
	// The prefix goes on over every opening message the two share: the workspace, then the tools behind call.
	sharedBytes = len(child.SystemInstructions) + len(toolsJSON)
	totalBytes, shared := sharedBytes, 0
	for i, message := range child.Messages {
		text := models.TextOf(message)
		totalBytes += len(text)
		if i == shared && i < len(parent.Messages) && text == models.TextOf(parent.Messages[i]) {
			sharedBytes += len(text)
			shared++
		}
	}
	opening := models.ModelRequest{Messages: child.Messages[:shared]}
	for _, tool := range subagentTools {
		if told(opening)[tool] == "" {
			t.Fatalf("the %d opening messages a fresh child shares with its parent do not define %s", shared, tool)
		}
	}
	return sharedBytes, float64(sharedBytes) * 100.0 / float64(totalBytes)
}

// firstRequests plays a parent that spawns a fresh child in a workspace with a
// long AGENTS.md, and returns the first request of each.
func firstRequests(t *testing.T) (parent, child models.ModelRequest) {
	t.Helper()
	const rule = "Rule line for prompt-cache prefix alignment verification.\n"
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "AGENTS.md"), []byte("# Project Rules\n"+strings.Repeat(rule, measureAgentsBytes/len(rule))), 0o600); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}
	var mu sync.Mutex
	asked := 0
	reg := registry.New(registry.Config{GlobalDir: t.TempDir()})
	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		if lastIsToolResult(req) {
			return testkit.Text("ok"), nil
		}
		mu.Lock()
		defer mu.Unlock()
		asked++
		if strings.Contains(lastUserText(req), "prefix-child") {
			child = req
			return testkit.Text("ok"), nil
		}
		parent = req
		return testkit.ToolCalls(models.ToolCall{
			ID:        "sp-pref",
			ToolID:    contract.ToolSpawn,
			Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "prefix-child"}),
		}), nil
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
	session := r.create(ws)
	if status, code := r.prompt(session.ID, contract.Prompt{Text: "prefix-parent"}); status != http.StatusAccepted {
		t.Fatalf("prefix prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "prefix completes", func() bool { return r.runsEnded(session.ID, core.RunStatusCompleted) == 1 })
	mu.Lock()
	defer mu.Unlock()
	if asked != 2 {
		t.Fatalf("the model was asked %d times before a result, want once by the parent and once by the child", asked)
	}
	return parent, child
}

// checkOnePrefix checks that a fresh child asks for the cache of its parent,
// with the same instruction, tools and opening message.
func checkOnePrefix(t *testing.T, parent, child models.ModelRequest) {
	t.Helper()
	if parent.CacheKey == "" || child.CacheKey != parent.CacheKey {
		t.Fatalf("CacheKey mismatch: parent=%q child=%q", parent.CacheKey, child.CacheKey)
	}
	if child.SystemInstructions != parent.SystemInstructions {
		t.Fatal("fresh child SystemInstructions diverged from parent")
	}
	if !slices.Equal(toolNames(child.Tools), toolNames(parent.Tools)) {
		t.Fatalf("fresh child tools diverged: parent=%v child=%v", toolNames(parent.Tools), toolNames(child.Tools))
	}
	if len(parent.Messages) < 2 || len(child.Messages) < 2 {
		t.Fatalf("expected hoisted workspace_context message; parent=%d child=%d", len(parent.Messages), len(child.Messages))
	}
	above, below := parent.Messages[0], child.Messages[0]
	if text := models.TextOf(above); above.Role != models.RoleNotice || !strings.Contains(text, "Project Rules") || text != models.TextOf(below) {
		t.Fatalf("fresh child opening workspace_context did not byte-match parent: parentRole=%s childRole=%s", above.Role, below.Role)
	}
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
