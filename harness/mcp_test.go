package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/mcppool"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpEcho is an MCP server over streamable HTTP with one tool, echo, that
// counts the sessions its clients open.
type mcpEcho struct {
	url     string
	mu      sync.Mutex
	inits   int
	deleted chan struct{}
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
	e := &mcpEcho{deleted: make(chan struct{})}
	deleted := sync.OnceFunc(func() { close(e.deleted) })
	served := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		if bytes.Contains(body, []byte(`"method":"initialize"`)) {
			e.mu.Lock()
			e.inits++
			e.mu.Unlock()
		}
		handler.ServeHTTP(w, r)
		if r.Method == http.MethodDelete {
			deleted()
		}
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

// newMCPPool writes the server definitions and opens their pool.
func newMCPPool(t *testing.T, servers map[string]any) (*mcppool.Pool, string) {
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
	return pool, global
}

// mcpRig gives a Daemon the pool and its configuration directory.
func mcpRig(t *testing.T, servers map[string]any, edit func(*testConfig)) (*rig, string) {
	t.Helper()
	pool, global := newMCPPool(t, servers)
	return newRig(t, nil, func(c *testConfig) {
		c.GlobalDir, c.MCP = global, pool
		edit(c)
	}), global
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
			return models.TextOf(m)
		}
	}
	return ""
}

// The model of two Sessions sees an MCP server's tool upfront from Turn 1,
// calls it directly without search_tools, and reads its result; the two share
// one session with the server.
func TestAnMCPToolReachesEverySession(t *testing.T) {
	t.Parallel()
	echo := newMCPEcho(t)
	scripts := func(id models.ToolCallID) []testkit.Script {
		return []testkit.Script{
			testkit.ToolCalls(mcpCall(t, id, "fix.echo", map[string]string{"text": string(id)})),
			testkit.Text("done"),
		}
	}
	model := testkit.NewFakeModel(append(scripts("one"), scripts("two")...)...)
	r, _ := mcpRig(t, map[string]any{"fix": map[string]any{"url": echo.url}}, withModel(model))
	for i, id := range []models.ToolCallID{"one", "two"} {
		session := r.create(t.TempDir())
		if status, code := r.prompt(session.ID, contract.Prompt{Text: "echo " + string(id)}); status != http.StatusAccepted {
			t.Fatalf("prompt %s = %d %s", id, status, code)
		}
		eventually(t, "the Run of "+string(id), func() bool { return r.runsEnded(session.ID, core.RunStatusCompleted) == 1 })
		requests := model.Requests()
		turn1Tools := requests[2*i].Tools
		if !slices.ContainsFunc(turn1Tools, func(spec models.ToolSpec) bool { return spec.ID == "fix.echo" }) {
			t.Errorf("Turn 1 of %s lacks fix.echo in request.Tools", id)
		}
		if slices.ContainsFunc(turn1Tools, func(spec models.ToolSpec) bool { return spec.ID == models.SearchToolName }) {
			t.Errorf("Turn 1 of %s unexpectedly includes legacy search_tools", id)
		}
		if got := toolResultText(requests[2*i+1], id); got != "echo: "+string(id) {
			t.Errorf("the model read %q of the call %s, want the tool's result", got, id)
		}
	}
	if got := echo.sessions(); got != 1 {
		t.Errorf("the server was opened %d times, want once for both Sessions", got)
	}
}

// TestConcurrentSessionsShareOneMCPProcess overlaps two Runs calling an upfront
// MCP tool. The HTTP fixture counts shared MCP connections.
func TestConcurrentSessionsShareOneMCPProcess(t *testing.T) {
	t.Parallel()
	echo := newMCPEcho(t)
	use := func(call models.ToolCall) func() (testkit.Script, error) {
		return func() (testkit.Script, error) { return testkit.ToolCalls(call), nil }
	}
	echoOne := use(mcpCall(t, "one", "fix.echo", map[string]string{"text": "one"}))
	echoTwo := use(mcpCall(t, "two", "fix.echo", map[string]string{"text": "two"}))
	g := newGates(echoOne, echoTwo, answer("done"), answer("done"))
	model := g.model()
	r, _ := mcpRig(t, map[string]any{"fix": map[string]any{"url": echo.url}}, withModel(model))

	first, second := r.create(t.TempDir()), r.create(t.TempDir())
	for _, id := range []string{first.ID, second.ID} {
		if status, code := r.prompt(id, contract.Prompt{Text: "use fix.echo"}); status != http.StatusAccepted {
			t.Fatalf("prompt %s = %d %s", id, status, code)
		}
	}
	eventually(t, "both Runs to reach Turn 1", func() bool { return g.count() == 2 })
	g.open(0)
	g.open(1)
	eventually(t, "both Runs to read their tool results", func() bool { return g.count() == 4 })
	results := model.Requests()[2:4]
	for _, id := range []models.ToolCallID{"one", "two"} {
		want := "echo: " + string(id)
		if !slices.ContainsFunc(results, func(req models.ModelRequest) bool { return toolResultText(req, id) == want }) {
			t.Errorf("neither Run received %q for call %s", want, id)
		}
	}
	g.open(2)
	g.open(3)
	for _, id := range []string{first.ID, second.ID} {
		eventually(t, "Run to complete in "+id, func() bool { return r.runsEnded(id, core.RunStatusCompleted) == 1 })
		if !slices.ContainsFunc(r.storedOf(id), func(event core.Event) bool {
			reply, ok := event.(core.ReplyEnded)
			return ok && models.TextOf(reply.Message) == "done"
		}) {
			t.Errorf("Run in %s did not write the final reply", id)
		}
	}
	if got := echo.sessions(); got != 1 {
		t.Errorf("MCP connections opened = %d, want 1 across both Runs", got)
	}
}

// TestEvalMCPServerAnswersViaPool exercises the Python fixture over stdio.
func TestEvalMCPServerAnswersViaPool(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs("../eval/tasks/ask-an-mcp-server/server.py")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(script); err != nil {
		t.Fatal(err)
	}
	pool, _ := newMCPPool(t, map[string]any{"vault": map[string]any{"command": "python3", "args": []string{script}}})
	ctx, cancel := context.WithTimeout(t.Context(), waitFor)
	defer cancel()
	info, err := pool.Check(ctx, "vault")
	if err != nil || info.State != contract.MCPStateConnected {
		t.Fatalf("checking the vault = %+v, %v", info, err)
	}
	want := map[string]string{
		"release_code":  "AURORA-RELEASE-9472",
		"owner_contact": "team-amber@internal.example",
	}
	if len(info.Tools) != len(want) {
		t.Fatalf("vault lists %+v, want %d tools", info.Tools, len(want))
	}
	for _, tool := range info.Tools {
		if want[tool.Name] == "" || tool.Description == "" {
			t.Errorf("unexpected vault tool: %+v", tool)
		}
	}
	sets, _, release := pool.Pin()
	defer release()
	if len(sets) != 1 || sets[0].Spec().Name != "vault" {
		t.Fatalf("pool pinned %v, want the vault", sets)
	}
	verifyVaultTools(t, ctx, sets[0], want)
}

// verifyVaultTools calls every expected read-only tool and checks its answer.
func verifyVaultTools(t *testing.T, ctx context.Context, set models.ToolSet, want map[string]string) {
	t.Helper()
	tools, err := set.Tools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != len(want) {
		t.Fatalf("vault offers %d tools, want %d", len(tools), len(want))
	}
	for _, tool := range tools {
		spec := tool.Spec()
		if want[spec.ID] == "" || spec.Effect != models.ToolEffectRead {
			t.Errorf("unexpected vault tool: %+v", spec)
			continue
		}
		use := models.ToolUse{CallID: models.ToolCallID(spec.ID), ToolID: spec.ID, Arguments: json.RawMessage(`{"service":"aurora"}`)}
		result, err := tool.Execute(ctx, use, nil)
		got := models.TextOf(models.Message{Parts: result.Content})
		if err != nil || result.Status != models.ToolResultStatusOK || got != want[spec.ID] {
			t.Errorf("%s = %q (%s), %v, want %q", spec.ID, got, result.Status, err, want[spec.ID])
		}
	}
}

func TestFollowOnRunHoldsPinnedMCPServers(t *testing.T) {
	t.Parallel()
	echo := newMCPEcho(t)
	call := mcpCall(t, "echo", "fix.echo", map[string]string{"text": "follow-on"})
	g := newGates(refuse(), func() (testkit.Script, error) { return testkit.ToolCalls(call), nil },
		answer("done"), answer("frozen"), answer("no MCP"))
	g.open(1)
	g.open(3)
	g.open(4)
	model := g.model()
	workspaces := registry.New(registry.Config{})
	r, global := mcpRig(t, map[string]any{"fix": map[string]any{"url": echo.url}}, func(c *testConfig) {
		withModel(model)(c)
		c.Pin = func(id models.SessionID, workspace string) (func(), error) {
			_, release, err := workspaces.Pin(id, workspace)
			return release, err
		}
	})
	s := r.create(t.TempDir())
	id := models.SessionID(s.ID)
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "start"}); status != http.StatusAccepted {
		t.Fatalf("first prompt = %d %s", status, code)
	}
	eventually(t, "the first model call", func() bool { return g.count() == 1 })
	snapshot := workspaces.Pinned(id)
	if snapshot == nil {
		t.Fatal("the first Run has no workspace pin")
	}
	status, sent := r.send(s.ID, contract.MessageFollowUp, "use fix.echo")
	if status != http.StatusAccepted || !sent.Queued || sent.MessageID == "" {
		t.Fatalf("follow-up = %d %+v, want queued", status, sent)
	}
	if err := os.WriteFile(filepath.Join(global, contract.MCPFile), []byte(`{"mcpServers":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var list contract.MCPServerList
	if status := r.do(http.MethodGet, contract.RouteMCPServers, nil, &list); status != http.StatusOK || len(list.Servers) != 0 {
		t.Fatalf("MCP server list = %d %+v, want no servers", status, list)
	}
	g.open(0)
	eventually(t, "the follow-on Run to read the tool result", func() bool { return g.count() == 3 })
	if got := toolResultText(model.Requests()[2], call.ID); got != "echo: follow-on" {
		t.Errorf("follow-on tool result = %q, want echo: follow-on", got)
	}
	if got := workspaces.Pinned(id); got != snapshot {
		t.Error("the follow-on Run lost the first Run's workspace pin")
	}
	select {
	case <-echo.deleted:
		t.Error("the retired MCP session closed before the follow-on Run ended")
	default:
	}
	g.open(2)
	eventually(t, "the follow-on Run to complete", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	select {
	case <-echo.deleted:
	case <-time.After(waitFor):
		t.Fatal("the retired MCP session stayed open after the follow-on Run ended")
	}
	if workspaces.Pinned(id) != nil || snapshot.Readers() != 0 {
		t.Error("the workspace pin remained after the follow-on Run ended")
	}
	eventually(t, "the follow-on Run to leave the Harness", func() bool { return !r.h.isRunning(s.ID) })
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "continue same session"}); status != http.StatusAccepted {
		t.Fatalf("third prompt = %d %s", status, code)
	}
	eventually(t, "the third Run to complete", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 2 })
	// Existing Session keeps its frozen tool list unchanged until compaction.
	if !slices.ContainsFunc(model.Requests()[3].Tools, func(spec models.ToolSpec) bool { return spec.ID == "fix.echo" }) {
		t.Error("the existing Session dropped fix.echo before compaction")
	}
	// A brand-new Session created after removal omits fix.echo.
	fresh := r.create(t.TempDir())
	if status, code := r.prompt(fresh.ID, contract.Prompt{Text: "start fresh"}); status != http.StatusAccepted {
		t.Fatalf("fresh prompt = %d %s", status, code)
	}
	eventually(t, "the fresh Run to complete", func() bool { return r.runsEnded(fresh.ID, core.RunStatusCompleted) == 1 })
	if tools := model.Requests()[4].Tools; slices.ContainsFunc(tools, func(spec models.ToolSpec) bool {
		return strings.HasPrefix(spec.ID, "fix.") || strings.Contains(spec.Description, "fix.echo")
	}) {
		t.Error("the fresh Session still offered fix.echo")
	}
	var started []models.RunID
	var follow models.RunID
	for _, event := range r.storedOf(s.ID) {
		switch e := event.(type) {
		case core.RunStarted:
			started = append(started, e.RunID)
		case core.MessageCommitted:
			if string(e.Message.ID) == sent.MessageID && e.Source == core.MessageSourceFollowUp {
				follow = e.RunID
			}
		}
	}
	if len(started) != 3 || follow != started[1] {
		t.Fatalf("Run IDs = %v, queued message committed in %q, want the second of three Runs", started, follow)
	}
}

func TestUnreachableMCPServerDoesNotDelayPromptAdmission(t *testing.T) {
	t.Parallel()
	entered, release := make(chan struct{}), make(chan struct{})
	markEntered := sync.OnceFunc(func() { close(entered) })
	unblock := sync.OnceFunc(func() { close(release) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		markEntered()
		select {
		case <-release:
			http.Error(w, "MCP unavailable", http.StatusServiceUnavailable)
		case <-req.Context().Done():
		}
	}))
	t.Cleanup(server.Close)
	r, _ := mcpRig(t, map[string]any{"slow": map[string]any{"url": server.URL}}, withModel(testkit.NewFakeModel(testkit.Text("done"))))
	defer unblock()
	s := r.create(t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), waitFor)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, r.server.URL+path(contract.RoutePrompt, s.ID), strings.NewReader(`{"text":"start"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := r.server.Client().Do(request)
	if err != nil {
		t.Fatalf("the prompt did not return while MCP was blocked: %v", err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("prompt status = %d, want %d", response.StatusCode, http.StatusAccepted)
	}
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("the MCP request did not reach the blocked endpoint")
	}
	unblock()
	eventually(t, "the Run to complete after MCP fails", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	if err := r.h.Close(ctx); err != nil {
		t.Fatalf("Close after the blocked MCP request: %v", err)
	}
}

// A server that cannot start fails no Run: the Run goes on without its tools,
// and the list shows it failed.
func TestAFailingMCPServerFailsNoRun(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("done"))
	r, global := mcpRig(t, map[string]any{"bad": map[string]any{"command": filepath.Join(t.TempDir(), "no-such-server")}}, withModel(model))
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
	t.Parallel()
	const secret = "SECRET-VALUE-9"
	echo := newMCPEcho(t)
	r, global := mcpRig(t, map[string]any{"kept": map[string]any{"command": "x", "env": map[string]string{"K": secret}}}, withModel(testkit.NewFakeModel()))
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
