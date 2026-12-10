package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/mcppool"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpEcho is an MCP server over streamable HTTP with one tool, echo, that
// counts the sessions its clients open.
type mcpEcho struct {
	url   string
	mu    sync.Mutex
	inits int
}

// newMCPEcho serves an mcpEcho until the test ends, after what the test
// closes later.
func newMCPEcho(t *testing.T) *mcpEcho {
	t.Helper()
	server := sdk.NewServer(&sdk.Implementation{Name: "echo", Version: "1"}, nil)
	schema := map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}}
	server.AddTool(&sdk.Tool{Name: "echo", Description: "Echo the text.", Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}, InputSchema: schema},
		func(_ context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			var args struct {
				Text string `json:"text"`
			}
			_ = json.Unmarshal(req.Params.Arguments, &args)
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "echo: " + args.Text}}}, nil
		})
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
	e := &mcpEcho{}
	served := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		if bytes.Contains(body, []byte(`"method":"initialize"`)) {
			e.mu.Lock()
			e.inits++
			e.mu.Unlock()
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(served.Close)
	e.url = served.URL
	return e
}

// sessions counts the sessions clients opened.
func (e *mcpEcho) sessions() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.inits
}

// mcpRig is a rig whose GlobalDir names the MCP servers of servers, with the
// Pool over it.
func mcpRig(t *testing.T, model *testkit.FakeModel, servers map[string]any) (*rig, string) {
	t.Helper()
	global := t.TempDir()
	raw, err := json.Marshal(map[string]any{"mcpServers": servers})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(global, contract.MCPFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	pool := mcppool.New(mcppool.Config{Dir: global})
	t.Cleanup(func() { _ = pool.Close() })
	return newRig(t, model, func(c *testConfig) { c.GlobalDir, c.MCP = global, pool }), global
}

// mcpCall is a Tool Call of a tool, with arguments.
func mcpCall(t *testing.T, id models.ToolCallID, tool string, arguments any) models.ToolCall {
	t.Helper()
	raw, err := json.Marshal(arguments)
	if err != nil {
		t.Fatal(err)
	}
	return models.ToolCall{ID: id, ToolID: tool, Arguments: raw}
}

// toolResultText is the text of the Tool Result of a call in a request, or
// empty.
func toolResultText(r models.ModelRequest, id models.ToolCallID) string {
	for _, m := range r.Messages {
		if m.ToolResult != nil && m.ToolResult.CallID == id {
			return models.TextOf(models.Message{Parts: m.ToolResult.Content})
		}
	}
	return ""
}

// The model of two Sessions loads an MCP server's tool, calls it and reads its
// result; the two share one session with the server.
func TestAnMCPToolReachesEverySession(t *testing.T) {
	echo := newMCPEcho(t)
	scripts := func(id models.ToolCallID) []testkit.Script {
		return []testkit.Script{
			testkit.ToolCalls(mcpCall(t, "load-"+id, models.SearchToolName, map[string]any{"names": []string{"fix.echo"}})),
			testkit.ToolCalls(mcpCall(t, id, "fix.echo", map[string]string{"text": string(id)})),
			testkit.Text("done"),
		}
	}
	model := testkit.NewFakeModel(append(scripts("one"), scripts("two")...)...)
	r, _ := mcpRig(t, model, map[string]any{"fix": map[string]any{"url": echo.url}})
	for i, id := range []models.ToolCallID{"one", "two"} {
		session := r.create(t.TempDir())
		if status, code := r.prompt(session.ID, contract.Prompt{Text: "echo " + string(id)}); status != http.StatusAccepted {
			t.Fatalf("prompt %s = %d %s", id, status, code)
		}
		eventually(t, "the Run of "+string(id), func() bool { return r.runsEnded(session.ID, core.RunStatusCompleted) == 1 })
		requests := model.Requests()
		if got := toolResultText(requests[3*i+2], id); got != "echo: "+string(id) {
			t.Errorf("the model read %q of the call %s, want the tool's result", got, id)
		}
	}
	if got := echo.sessions(); got != 1 {
		t.Errorf("the server was opened %d times, want once for both Sessions", got)
	}
}

// A server that cannot start fails no Run: the Run goes on without its tools,
// and the list shows it failed.
func TestAFailingMCPServerFailsNoRun(t *testing.T) {
	model := testkit.NewFakeModel(testkit.Text("done"))
	r, global := mcpRig(t, model, map[string]any{"bad": map[string]any{"command": filepath.Join(t.TempDir(), "no-such-server")}})
	session := r.create(t.TempDir())
	if status, code := r.prompt(session.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	eventually(t, "the Run", func() bool { return r.runsEnded(session.ID, core.RunStatusCompleted) == 1 })
	var list contract.MCPServerList
	if status := r.do(http.MethodGet, contract.RouteMCPServers, nil, &list); status != http.StatusOK {
		t.Fatalf("list = %d", status)
	}
	if len(list.Servers) != 1 || list.Servers[0].State != contract.MCPStateFailed || list.Servers[0].Error == "" {
		t.Errorf("list = %+v, want bad failed with its error", list)
	}
	if list.Path != filepath.Join(global, contract.MCPFile) {
		t.Errorf("path = %q", list.Path)
	}
}

// The routes add, turn off, check and remove a server, keep the file's other
// entries, and never answer with the value of an env or a header.
func TestTheMCPRoutes(t *testing.T) {
	const secret = "SECRET-VALUE-9"
	echo := newMCPEcho(t)
	r, global := mcpRig(t, testkit.NewFakeModel(), map[string]any{"kept": map[string]any{"command": "x", "env": map[string]string{"K": secret}}})
	var answers []any
	answer := func(method, route string, body any, want int) contract.MCPServerInfo {
		t.Helper()
		var info contract.MCPServerInfo
		var out any = &info
		if want == http.StatusNoContent {
			out = nil
		}
		if status := r.do(method, route, body, out); status != want {
			t.Fatalf("%s %s = %d, want %d", method, route, status, want)
		}
		answers = append(answers, info)
		return info
	}
	added := answer(http.MethodPost, contract.RouteMCPServers, contract.MCPServer{Name: "web", URL: echo.url, Headers: map[string]string{"Authorization": "Bearer " + secret}}, http.StatusOK)
	if added.Kind != contract.MCPKindHTTP || added.State != contract.MCPStateIdle || added.HeaderNames[0] != "Authorization" {
		t.Errorf("added = %+v", added)
	}
	checked := answer(http.MethodPost, path(contract.RouteCheckMCPServer, "web"), nil, http.StatusOK)
	if checked.State != contract.MCPStateConnected || len(checked.Tools) != 1 || checked.Tools[0].Name != "echo" {
		t.Errorf("checked = %+v, want connected with its tool", checked)
	}
	off := true
	if got := answer(http.MethodPost, path(contract.RouteMCPServer, "web"), contract.ChangeMCPServer{Disabled: &off}, http.StatusOK); got.State != contract.MCPStateOff {
		t.Errorf("turned off = %+v", got)
	}
	var list contract.MCPServerList
	r.do(http.MethodGet, contract.RouteMCPServers, nil, &list)
	answers = append(answers, list)
	if len(list.Servers) != 2 || list.Servers[0].Name != "kept" || list.Servers[1].Name != "web" || !list.Servers[1].Disabled {
		t.Errorf("list = %+v", list)
	}
	answer(http.MethodDelete, path(contract.RouteMCPServer, "web"), nil, http.StatusNoContent)
	var missing struct {
		Code string `json:"code"`
	}
	if status := r.do(http.MethodDelete, path(contract.RouteMCPServer, "web"), nil, &missing); status != http.StatusNotFound {
		t.Errorf("removing it again = %d %s, want 404", status, missing.Code)
	}
	if status := r.do(http.MethodPost, contract.RouteMCPServers, contract.MCPServer{Name: "a.b", Command: "x"}, &missing); status != http.StatusBadRequest {
		t.Errorf("a name with a dot = %d %s, want 400", status, missing.Code)
	}
	for _, a := range answers {
		raw, _ := json.Marshal(a)
		if strings.Contains(string(raw), secret) {
			t.Errorf("an answer holds a secret: %s", raw)
		}
	}
	raw, err := os.ReadFile(filepath.Join(global, contract.MCPFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), secret) || strings.Contains(string(raw), `"web"`) {
		t.Errorf("the file lost the kept entry or kept the removed one: %s", raw)
	}
}
