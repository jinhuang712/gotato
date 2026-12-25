package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/harness"
	"github.com/jinhuang712/gotato/harness/cmd/mcp"
	"github.com/jinhuang712/gotato/harness/cmd/mcp/mcppool"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/offertest"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// The model of two Sessions is told of a server's tool at the first Turn, runs
// it with call and reads its result, over one connection to the server.
func TestAnMCPToolReachesEverySession(t *testing.T) {
	t.Parallel()
	echo, ids := serveEcho(t), []models.ToolCallID{"one", "two"}
	var scripts []testkit.Script
	for _, id := range ids {
		scripts = append(scripts, testkit.ToolCalls(through(t, id, "fix.echo", map[string]string{"text": string(id)})), testkit.Text("done"))
	}
	model := testkit.NewFakeModel(scripts...)
	d := newDesk(t, model, map[string]any{"fix": at(echo.url)})
	if status, err := d.client.Status(t.Context()); err != nil || !slices.Equal(status.Extensions, []string{contract.ExtensionMCP}) {
		t.Errorf("the extensions are %q (%v), want MCP", status.Extensions, err)
	}
	for i, id := range ids {
		d.run(d.session(), "echo "+string(id))
		requests := model.Requests()
		if got := offertest.OfServers(requests[2*i]); !slices.Equal(got, []string{"fix.echo"}) {
			t.Errorf("Turn 1 of %s tells of the tools %q, want fix.echo", id, got)
		}
		if got := resultOf(requests[2*i+1], id); got != "echo: "+string(id) {
			t.Errorf("the model read %q of the call %s, want the tool's result", got, id)
		}
	}
	if got := echo.opened.Load(); got != 1 {
		t.Errorf("two Sessions opened %d connections to the server, want one they share", got)
	}
}

// Two Runs that go at the same time share the connection too.
func TestConcurrentSessionsShareOneMCPConnection(t *testing.T) {
	t.Parallel()
	echo := serveEcho(t)
	call := through(t, "call", "fix.echo", map[string]string{"text": "both"})
	var arrived, answered atomic.Int32
	both := make(chan struct{})
	model := testkit.NewFuncModel(func(ctx context.Context, request models.ModelRequest) (testkit.Script, error) {
		if results := testkit.ToolResults(request); len(results) > 0 {
			if slices.Equal(results, []string{"echo: both"}) {
				answered.Add(1)
			}
			return testkit.Text("done"), nil
		}
		if arrived.Add(1) == 2 {
			close(both)
		}
		select {
		case <-both:
			return testkit.ToolCalls(call), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	d := newDesk(t, model, map[string]any{"fix": at(echo.url)})
	sessions := []string{d.session(), d.session()}
	for _, session := range sessions {
		d.prompt(session, "echo both")
	}
	for _, session := range sessions {
		completed(t, d.client, session)
	}
	if got := answered.Load(); got != 2 {
		t.Errorf("%d of two Runs read the tool's result", got)
	}
	if got := echo.opened.Load(); got != 1 {
		t.Errorf("two Runs opened %d connections to the server, want one they share", got)
	}
}

// A follow-on Run has the servers of the admission it runs under, whatever the
// file says by then, and a server that left the file closes once that Run ended.
func TestAFollowOnRunHoldsItsMCPServers(t *testing.T) {
	t.Parallel()
	const followUp = "use the echo"
	echo := serveEcho(t)
	call := through(t, "call", "fix.echo", map[string]string{"text": "follow-on"})
	fail, finish := make(chan struct{}), make(chan struct{})
	model := testkit.NewFuncModel(func(ctx context.Context, request models.ModelRequest) (testkit.Script, error) {
		gate, script, err := fail, testkit.Script(nil), errors.New("the provider said no")
		switch {
		case len(testkit.ToolResults(request)) > 0:
			gate, script, err = finish, testkit.Text("done"), nil
		case strings.Contains(testkit.UserText(request), followUp):
			return testkit.ToolCalls(call), nil
		}
		select {
		case <-gate:
			return script, err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	d := newDesk(t, model, map[string]any{"fix": at(echo.url)})
	session := d.session()
	d.prompt(session, "start")
	testkit.Eventually(t, "the first model call", func() bool { return model.Calls() == 1 })
	if sent, err := d.client.Send(t.Context(), session, contract.Message{Kind: contract.MessageFollowUp, Text: followUp}); err != nil || !sent.Queued {
		t.Fatalf("Send = %+v, %v; want the follow-up queued", sent, err)
	}

	writeServers(t, d.global, map[string]any{})
	if list, err := d.client.MCPServers(t.Context()); err != nil || len(list.Servers) != 0 {
		t.Fatalf("the servers after the edit = %+v, %v; want none", list, err)
	}
	close(fail)
	testkit.Eventually(t, "the follow-on Run to read the tool's result", func() bool { return model.Calls() == 3 })
	if got := resultOf(model.Requests()[2], call.ID); got != "echo: follow-on" {
		t.Errorf("the follow-on Run read %q of the server's tool", got)
	}
	if isClosed(echo.closed) {
		t.Error("the server closed under the follow-on Run")
	}
	close(finish)
	completed(t, d.client, session)
	testkit.Eventually(t, "the server that left the file to close", func() bool { return isClosed(echo.closed) })
}

// No admission waits for a server to answer: the first Turn lists it, and goes
// on without it when it fails.
func TestAnUnreachableMCPServerDoesNotDelayPromptAdmission(t *testing.T) {
	t.Parallel()
	reached, release := make(chan struct{}), make(chan struct{})
	reach, open := sync.OnceFunc(func() { close(reached) }), sync.OnceFunc(func() { close(release) })
	served := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reach()
		<-release
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(served.Close)
	t.Cleanup(open)
	model := testkit.NewFakeModel(testkit.Text("done"))
	d := newDesk(t, model, map[string]any{"slow": at(served.URL)})
	session := d.session()
	d.prompt(session, "start")
	testkit.Eventually(t, "the server to be asked", func() bool { return isClosed(reached) })
	if got := model.Calls(); got != 0 {
		t.Errorf("the model was called %d times before the first Turn knew its tools", got)
	}
	open()
	completed(t, d.client, session)
	if request, _ := model.LastRequest(); len(offertest.OfServers(request)) != 0 {
		t.Errorf("the model was told of the tools %q of a server that failed", offertest.OfServers(request))
	}
}

// A server that cannot start fails no Run, and the list says what is wrong and
// in which file.
func TestAFailingMCPServerFailsNoRun(t *testing.T) {
	t.Parallel()
	d := newDesk(t, testkit.NewFakeModel(testkit.Text("done")),
		map[string]any{"bad": map[string]any{"command": filepath.Join(t.TempDir(), "no-such-server")}})
	d.run(d.session(), "hi")
	list, err := d.client.MCPServers(t.Context())
	if err != nil || len(list.Servers) != 1 {
		t.Fatalf("MCPServers = %+v, %v; want the one server", list, err)
	}
	if bad := list.Servers[0]; bad.State != contract.MCPStateFailed || bad.Error == "" {
		t.Errorf("the server = %+v, want failed with its error", bad)
	}
	if want := filepath.Join(d.global, contract.MCPFile); list.Path != want {
		t.Errorf("the list names the file %q, want %q", list.Path, want)
	}
}

// Whatever state the file is in, a Run completes, and it has the tools of the
// servers that are right and on, and of no other.
func TestEveryStateOfTheMCPFileCompletesARun(t *testing.T) {
	t.Parallel()
	echo := serveEcho(t)
	on, off := asJSON(t, at(echo.url)), asJSON(t, map[string]any{"url": echo.url, "disabled": true})
	for _, tc := range []struct {
		name string
		file string // "" is no file
		want []string
	}{
		{name: "absent"},
		{name: "blank", file: " "},
		{name: "no servers", file: `{"mcpServers":{}}`},
		{name: "all off", file: `{"mcpServers":{"a":` + off + `,"b":` + off + `}}`},
		{name: "does not parse", file: `{"mcpServers":`},
		{name: "partly right", file: `{"mcpServers":{"a":` + on + `,"b":` + off + `,"c":{"command":1}}}`, want: []string{"a.echo"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			model := testkit.NewFakeModel(testkit.Text("done"))
			cfg := deskConfig(t, model)
			if tc.file != "" {
				write(t, filepath.Join(cfg.GlobalDir, contract.MCPFile), tc.file)
			}
			d := openDesk(t, cfg)
			d.run(d.session(), "hi")
			request, _ := model.LastRequest()
			if got := offertest.OfServers(request); !slices.Equal(got, tc.want) {
				t.Errorf("the model was told of the tools %q of servers, want %q", got, tc.want)
			}
		})
	}
}

// errReadOnly refuses a change of an alternatingStore.
var errReadOnly = errors.New("the store is read-only")

// alternatingStore gives the next of its definitions at each read, as a
// configuration that changes between any two reads does.
type alternatingStore struct {
	mu    sync.Mutex
	defs  []contract.MCPServer
	reads int
}

func (s *alternatingStore) Load() (map[string]contract.MCPServer, []contract.Problem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	def := s.defs[s.reads%len(s.defs)]
	s.reads++
	return map[string]contract.MCPServer{def.Name: def}, nil, nil
}

func (*alternatingStore) Put(contract.MCPServer) error                  { return errReadOnly }
func (*alternatingStore) Change(string, contract.ChangeMCPServer) error { return errReadOnly }
func (*alternatingStore) Remove(string) error                           { return errReadOnly }

func (s *alternatingStore) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads
}

// An admission reads the definitions once, so a Run has the servers of one of
// them, and a prompt that is refused reads none.
func TestAnAdmissionReadsTheMCPServersOnce(t *testing.T) {
	t.Parallel()
	servers := &alternatingStore{defs: []contract.MCPServer{{Name: "one", URL: serveEcho(t).url}, {Name: "two", URL: serveEcho(t).url}}}
	gate := make(chan struct{})
	model := testkit.NewFakeModel(testkit.Text("done"))
	model.Block = gate
	cfg := deskConfig(t, model)
	cfg.ToolProvider = mcp.New(mcppool.Config{Store: servers})
	d := openDesk(t, cfg)
	session := d.session()
	d.prompt(session, "first")
	testkit.Eventually(t, "the model call", func() bool { return model.Calls() == 1 })
	if request, _ := model.LastRequest(); !slices.Equal(offertest.OfServers(request), []string{"one.echo"}) || servers.count() != 1 {
		t.Errorf("after %d reads the model was told of the tools %q, want those of one read", servers.count(), offertest.OfServers(request))
	}
	for what, text := range map[string]string{"blank": " ", "busy": "second"} {
		if err := d.client.Prompt(t.Context(), session, contract.Prompt{Text: text}); err == nil {
			t.Errorf("the %s prompt was accepted", what)
		}
	}
	if got := servers.count(); got != 1 {
		t.Errorf("after refused prompts the definitions were read %d times, want once", got)
	}
	close(gate)
	completed(t, d.client, session)
}

// The extension with no server on costs a conversation nothing: a request is
// what it is without the extension.
func TestWithNoServerOnARequestIsAsWithoutMCP(t *testing.T) {
	t.Parallel()
	echo := serveEcho(t)
	model := testkit.NewFakeModel(testkit.Text("done"))
	cfg, workspace := deskConfig(t, model), t.TempDir()
	writeServers(t, cfg.GlobalDir, map[string]any{"off": map[string]any{"url": echo.url, "disabled": true}})
	requestWith := func(provider harness.ToolProvider) string {
		t.Helper()
		cfg.ToolProvider = provider
		d := openDesk(t, cfg)
		defer d.close()
		d.workspace = workspace
		session := d.session()
		d.run(session, "hello")
		request, _ := model.LastRequest()
		said := []string{request.SystemInstructions, asJSON(t, request.Tools)}
		for _, m := range request.Messages {
			said = append(said, string(m.Role)+": "+strings.ReplaceAll(models.TextOf(m), session, "<session>"))
		}
		return strings.Join(said, "\n")
	}
	with, without := requestWith(cfg.ToolProvider), requestWith(nil)
	if with != without {
		t.Errorf("with MCP and no server on the request is\n%s\nand without MCP\n%s", with, without)
	}
	if got := echo.opened.Load(); got != 0 {
		t.Errorf("a server that is off was connected %d times", got)
	}
}

// The server the Evals ask answers through the extension: its tools are named
// for it, only read, and give what the task looks for.
func TestTheEvalMCPServerAnswers(t *testing.T) {
	t.Parallel()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("the Evals' server needs python3")
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "..", "eval", "tasks", "ask-an-mcp-server", "server.py"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeServers(t, dir, map[string]any{"vault": map[string]any{"command": python, "args": []string{script}}})
	provider := mcp.New(mcppool.Config{Dir: dir})
	t.Cleanup(func() { _ = provider.Close() })
	pin, _ := provider.Pin()
	if pin == nil {
		t.Fatal("the server is not given")
	}
	defer pin.Release()
	ctx, cancel := context.WithTimeout(t.Context(), testkit.HangLimit)
	defer cancel()
	got := map[string]string{}
	for _, tool := range pin.List(ctx, "vault").Tools {
		spec := tool.Spec()
		if spec.Effect != models.ToolEffectRead {
			t.Errorf("%s has the effect %v, want one that only reads", spec.ID, spec.Effect)
		}
		result, err := tool.Execute(ctx, models.ToolUse{CallID: "c1", ToolID: spec.ID, Arguments: json.RawMessage(`{"service":"aurora"}`)}, nil)
		if err != nil {
			t.Fatalf("%s: %v", spec.ID, err)
		}
		got[spec.ID] = models.TextOf(models.Message{Parts: result.Content})
	}
	want := map[string]string{"vault.release_code": "AURORA-RELEASE-9472", "vault.owner_contact": "team-amber@internal.example"}
	if !maps.Equal(got, want) {
		t.Errorf("the tools answered %q, want %q", got, want)
	}
	if servers := provider.Servers(); len(servers) != 1 || servers[0].State != contract.MCPStateConnected || len(servers[0].Tools) != len(want) {
		t.Errorf("the servers = %+v, want the one connected with its tools", servers)
	}
}
