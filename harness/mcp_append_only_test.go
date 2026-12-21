package harness

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

func writeMCPServers(t *testing.T, global string, servers map[string]any) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"mcpServers": servers})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(global, contract.MCPFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func marshalTools(t *testing.T, specs []models.ToolSpec) []byte {
	t.Helper()
	raw, err := json.Marshal(specs)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func hasTool(specs []models.ToolSpec, id string) bool {
	return slices.ContainsFunc(specs, func(s models.ToolSpec) bool { return s.ID == id })
}

func hasNoticeText(req models.ModelRequest, kind, substr string) bool {
	prefix := "<system:" + kind + ">"
	for _, m := range req.Messages {
		text := models.TextOf(m)
		if m.Role == models.RoleNotice && strings.HasPrefix(text, prefix) && strings.Contains(text, substr) {
			return true
		}
	}
	return false
}

func toolResultError(r models.ModelRequest, id models.ToolCallID) string {
	for _, m := range r.Messages {
		if m.ToolResult != nil && m.ToolResult.CallID == id {
			if text := models.TextOf(m); text != "" {
				return text
			}
			return m.ToolResult.SafeError
		}
	}
	return ""
}

// Adding an MCP server after a Session started never mutates request.Tools or
// earlier messages: the Session receives an append-only mcp_changed notice and
// discovers/invokes the new server via mcp_search + call_tool, while a fresh
// Session gets the tool directly in request.Tools from Turn 1.
func TestHotReloadedMCPServerWorksViaProxyWithoutMutatingTools(t *testing.T) {
	t.Parallel()
	echo := newMCPEcho(t)
	model := testkit.NewFakeModel(
		testkit.Text("run 1 ok"),
		testkit.ToolCalls(mcpCall(t, "s1", contract.ToolMCPSearch, contract.MCPSearchArgs{Server: "fix"})),
		testkit.ToolCalls(mcpCall(t, "c1", contract.ToolCallTool, contract.CallToolArgs{Tool: "fix.echo", Arguments: map[string]any{"text": "hot"}})),
		testkit.Text("run 2 ok"),
		testkit.ToolCalls(mcpCall(t, "c2", "fix.echo", map[string]any{"text": "fresh"})),
		testkit.Text("fresh ok"),
	)
	r, global := mcpRig(t, map[string]any{}, withModel(model))
	s1 := r.create(t.TempDir())
	if status, code := r.prompt(s1.ID, contract.Prompt{Text: "hello"}); status != http.StatusAccepted {
		t.Fatalf("run 1 prompt = %d %s", status, code)
	}
	eventually(t, "run 1", func() bool { return r.runsEnded(s1.ID, core.RunStatusCompleted) == 1 })
	eventually(t, "run 1 idle", func() bool { return !r.h.isRunning(s1.ID) })

	writeMCPServers(t, global, map[string]any{"fix": map[string]any{"url": echo.url}})
	if status, code := r.prompt(s1.ID, contract.Prompt{Text: "use new server"}); status != http.StatusAccepted {
		t.Fatalf("run 2 prompt = %d %s", status, code)
	}
	eventually(t, "run 2", func() bool { return r.runsEnded(s1.ID, core.RunStatusCompleted) == 2 })

	reqs := model.Requests()
	if !bytes.Equal(marshalTools(t, reqs[0].Tools), marshalTools(t, reqs[1].Tools)) {
		t.Errorf("request.Tools mutated after hot-reloading MCP server")
	}
	if hasTool(reqs[1].Tools, "fix.echo") {
		t.Errorf("Run 2 unexpectedly injected fix.echo into frozen request.Tools")
	}
	if !hasNoticeText(reqs[1], postoffice.NoticeMCPChanged, "fix") {
		t.Errorf("Run 2 lacks mcp_changed notice for fix")
	}
	if got := toolResultText(reqs[2], "s1"); !strings.Contains(got, "fix.echo") || !strings.Contains(got, `"text"`) {
		t.Errorf("mcp_search result = %q, want fix.echo schema", got)
	}
	if got := toolResultText(reqs[3], "c1"); got != "echo: hot" {
		t.Errorf("call_tool result = %q, want echo: hot", got)
	}

	s2 := r.create(t.TempDir())
	if status, code := r.prompt(s2.ID, contract.Prompt{Text: "direct"}); status != http.StatusAccepted {
		t.Fatalf("fresh prompt = %d %s", status, code)
	}
	eventually(t, "fresh run", func() bool { return r.runsEnded(s2.ID, core.RunStatusCompleted) == 1 })
	reqs = model.Requests()
	if !hasTool(reqs[4].Tools, "fix.echo") {
		t.Errorf("brand-new Session lacks fix.echo in Turn 1 request.Tools")
	}
	if got := toolResultText(reqs[5], "c2"); got != "echo: fresh" {
		t.Errorf("direct fix.echo result = %q, want echo: fresh", got)
	}
}

// Compaction mechanically rebases frozen MCP tools so a server added mid-session
// is promoted directly into request.Tools immediately after compaction.
func TestCompactionRebasesHotReloadedMCPServerIntoActiveTools(t *testing.T) {
	t.Parallel()
	echo := newMCPEcho(t)
	big := strings.Repeat("work line ", 12_000)
	model := &scriptedModel{steps: []any{
		testkit.Text("run 1 ok"),
		testkit.ToolCalls(models.ToolCall{ID: "w1", ToolID: contract.ToolRead, Arguments: json.RawMessage(`{"path":"a.txt"}`)}),
		testkit.ToolCalls(models.ToolCall{ID: "w2", ToolID: contract.ToolRead, Arguments: json.RawMessage(`{"path":"b.txt"}`)}),
		overflowRefusal{},
		testkit.Text("## What happened\n- read files"),
		testkit.ToolCalls(mcpCall(t, "direct", "fix.echo", map[string]any{"text": "rebased"})),
		testkit.Text("done"),
	}}
	r, global := mcpRig(t, map[string]any{}, func(cfg *testConfig) {
		cfg.NewModel = func(string, string) (models.Model, error) { return model, nil }
		cfg.Tools = []models.Tool{stubTool{id: contract.ToolRead, body: big}}
	})
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "start"}); status != http.StatusAccepted {
		t.Fatalf("run 1 = %d %s", status, code)
	}
	eventually(t, "run 1", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	eventually(t, "run 1 idle", func() bool { return !r.h.isRunning(s.ID) })

	writeMCPServers(t, global, map[string]any{"fix": map[string]any{"url": echo.url}})
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "compact and use fix"}); status != http.StatusAccepted {
		t.Fatalf("run 2 = %d %s", status, code)
	}
	eventually(t, "run 2", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 2 })

	model.mu.Lock()
	reqs := slices.Clone(model.requests)
	model.mu.Unlock()
	// reqs[1] is Run 2 Turn 1 (pre-compaction, still frozen without fix.echo);
	// reqs[5] is the first post-compaction request (rebased with fix.echo).
	if len(reqs) < 7 {
		t.Fatalf("got %d model requests, want at least 7", len(reqs))
	}
	if hasTool(reqs[1].Tools, "fix.echo") {
		t.Errorf("pre-compaction request already contained fix.echo")
	}
	if !hasTool(reqs[5].Tools, "fix.echo") {
		t.Errorf("post-compaction request did not promote fix.echo into request.Tools")
	}
	if got := toolResultText(reqs[6], "direct"); got != "echo: rebased" {
		t.Errorf("post-compaction direct fix.echo result = %q, want echo: rebased", got)
	}
}

// Removing an MCP server mid-session keeps the Session's frozen tool list intact
// (returning a clean error if called) and emits an mcp_changed notice; compaction
// drops the removed server from request.Tools.
func TestRemovedMCPServerKeepsToolsFrozenUntilCompaction(t *testing.T) {
	t.Parallel()
	echo := newMCPEcho(t)
	big := strings.Repeat("work line ", 12_000)
	model := &scriptedModel{steps: []any{
		testkit.Text("run 1 ok"),
		testkit.ToolCalls(mcpCall(t, "stale", "fix.echo", map[string]any{"text": "gone"})),
		testkit.ToolCalls(models.ToolCall{ID: "r1", ToolID: contract.ToolRead, Arguments: json.RawMessage(`{"path":"a.txt"}`)}),
		testkit.ToolCalls(models.ToolCall{ID: "r2", ToolID: contract.ToolRead, Arguments: json.RawMessage(`{"path":"b.txt"}`)}),
		overflowRefusal{},
		testkit.Text("## What happened\n- read files"),
		testkit.Text("done"),
	}}
	r, global := mcpRig(t, map[string]any{"fix": map[string]any{"url": echo.url}}, func(cfg *testConfig) {
		cfg.NewModel = func(string, string) (models.Model, error) { return model, nil }
		cfg.Tools = []models.Tool{stubTool{id: contract.ToolRead, body: big}}
	})
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "start"}); status != http.StatusAccepted {
		t.Fatalf("run 1 = %d %s", status, code)
	}
	eventually(t, "run 1", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	eventually(t, "run 1 idle", func() bool { return !r.h.isRunning(s.ID) })

	writeMCPServers(t, global, map[string]any{})
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "try removed then compact"}); status != http.StatusAccepted {
		t.Fatalf("run 2 = %d %s", status, code)
	}
	eventually(t, "run 2", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 2 })

	model.mu.Lock()
	reqs := slices.Clone(model.requests)
	model.mu.Unlock()
	if len(reqs) < 7 {
		t.Fatalf("got %d model requests, want at least 7", len(reqs))
	}
	if !bytes.Equal(marshalTools(t, reqs[0].Tools), marshalTools(t, reqs[1].Tools)) {
		t.Errorf("request.Tools mutated after removing MCP server before compaction")
	}
	if !hasNoticeText(reqs[1], postoffice.NoticeMCPChanged, "fix") {
		t.Errorf("Run 2 lacks mcp_changed notice for removed server fix")
	}
	if got := toolResultError(reqs[2], "stale"); !strings.Contains(got, "not available") {
		t.Errorf("calling removed tool returned %q, want tombstone unavailability message", got)
	}
	if hasTool(reqs[6].Tools, "fix.echo") {
		t.Errorf("post-compaction request still contained removed tool fix.echo")
	}
}

// Re-freezing an empty MCP tool list after stored tools were cleared marks
// frozenMCPDirty so stale SessionMCPTools metadata is overwritten with "[]".
func TestFreezeEmptyMCPClearsStoredTools(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), nil)
	s := r.create("ws")
	r.h.mu.Lock()
	f := r.h.sessions[s.ID]
	f.frozenMCP = []frozenMCPTool{{ID: "fix.echo"}}
	f.mcpFrozen = true
	f.mcpInStore = true
	r.h.mu.Unlock()

	r.h.resetMCPFreeze(s.ID)
	r.h.freezeSessionMCP(s.ID, nil)

	update := r.h.titleUpdate(s.ID, "next")
	if got := update[contract.SessionMCPTools]; got != "[]" {
		t.Fatalf("SessionMCPTools update = %q, want []", got)
	}
}
