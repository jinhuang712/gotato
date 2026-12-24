package harness

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// The model of two Sessions is told of a server's tool at the first Turn, runs
// it with call, and reads its result.
func TestAToolOfAServerReachesEverySession(t *testing.T) {
	t.Parallel()
	scripts := func(id models.ToolCallID) []testkit.Script {
		return []testkit.Script{
			testkit.ToolCalls(through(t, id, "fix.echo", map[string]string{"text": string(id)})),
			testkit.Text("done"),
		}
	}
	model := testkit.NewFakeModel(append(scripts("one"), scripts("two")...)...)
	r, provider := mcpRig(t, map[string]*fakeServer{"fix": newFakeServer(echoTool{})}, withModel(model))
	for i, id := range []models.ToolCallID{"one", "two"} {
		session := r.create(t.TempDir())
		r.completes(session.ID, contract.Prompt{Text: "echo " + string(id)}, 1)
		requests := model.Requests()
		if got := serverTools(requests[2*i]); !slices.Equal(got, []string{"fix.echo"}) {
			t.Errorf("Turn 1 of %s tells of the tools %q, want fix.echo", id, got)
		}
		if got := toolResultText(requests[2*i+1], id); got != "echo: "+string(id) {
			t.Errorf("the model read %q of the call %s, want the tool's result", got, id)
		}
	}
	if got := provider.readCount(); got != 2 {
		t.Errorf("two admissions read the servers %d times, want once each", got)
	}
}

// A follow-on Run has the servers of the admission it runs under, whatever the
// configuration says by then, and they are let go once, when it ended.
func TestFollowOnRunHoldsPinnedServers(t *testing.T) {
	t.Parallel()
	call := mcpCall(t, "echo", "fix.echo", map[string]string{"text": "follow-on"})
	g := newGates(refuse(), func() (testkit.Script, error) { return testkit.ToolCalls(call), nil },
		answer("done"), answer("told"), answer("no server"))
	g.open(1)
	g.open(3)
	g.open(4)
	model := g.model()
	workspaces := registry.New(registry.Config{})
	r, provider := mcpRig(t, map[string]*fakeServer{"fix": newFakeServer(echoTool{})}, func(c *testConfig) {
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
	testkit.Eventually(t, "the first model call", func() bool { return g.count() == 1 })
	snapshot := workspaces.Held(id)
	if snapshot == nil || snapshot.Readers() != 1 {
		t.Fatal("the first Run has no workspace pin")
	}
	status, sent := r.send(s.ID, contract.MessageFollowUp, "use fix.echo")
	if status != http.StatusAccepted || !sent.Queued || sent.MessageID == "" {
		t.Fatalf("follow-up = %d %+v, want queued", status, sent)
	}
	provider.edit(nil)
	g.open(0)
	testkit.Eventually(t, "the follow-on Run to read the tool result", func() bool { return g.count() == 3 })
	if got := toolResultText(model.Requests()[2], call.ID); got != "echo: follow-on" {
		t.Errorf("follow-on tool result = %q, want echo: follow-on", got)
	}
	if got := workspaces.Held(id); got != snapshot || snapshot.Readers() != 1 {
		t.Error("the follow-on Run lost the first Run's workspace pin")
	}
	pins := provider.held()
	if len(pins) != 1 || pins[0].released.Load() != 0 {
		t.Fatalf("the servers were held by %d admissions, or let go before the follow-on Run ended", len(pins))
	}
	g.open(2)
	testkit.Eventually(t, "the follow-on Run to complete", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	testkit.Eventually(t, "the release of the servers", func() bool { return pins[0].released.Load() == 1 })
	testkit.Eventually(t, "the follow-on Run to leave the Harness", func() bool { return !r.h.isRunning(s.ID) })
	testkit.Eventually(t, "the release of the workspace", func() bool { return snapshot.Readers() == 0 })
	if len(r.h.mcpServersOf(s.ID)) != 0 {
		t.Error("the Harness keeps the servers of a Run that ended")
	}
	r.completes(s.ID, contract.Prompt{Text: "continue same session"}, 2)
	if last := model.Requests()[3]; offerNotices(last, "no longer: fix.echo") != 1 || len(serverTools(last)) != 0 {
		t.Error("the next Run does not say that fix.echo went")
	}
	r.completes(r.create(t.TempDir()).ID, contract.Prompt{Text: "start fresh"}, 1)
	if offerNotices(model.Requests()[4], "fix.echo") != 0 {
		t.Error("the fresh Session still offered fix.echo")
	}
	if got := len(provider.held()); got != 1 {
		t.Errorf("%d admissions held servers, want the one that found a server", got)
	}
}

// No admission waits for a server to answer: the first Turn lists it, and goes
// on without it when it fails.
func TestASlowServerDoesNotDelayPromptAdmission(t *testing.T) {
	t.Parallel()
	slow := newFakeServer(echoTool{}).gated()
	slow.broken = true
	model := testkit.NewFakeModel(testkit.Text("done"))
	r, _ := mcpRig(t, map[string]*fakeServer{"slow": slow}, withModel(model))
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "start"}); status != http.StatusAccepted {
		close(slow.release)
		t.Fatalf("the prompt while a server is blocked = %d %s", status, code)
	}
	slow.waitAsked(t)
	if got := len(model.Requests()); got != 0 {
		t.Errorf("the model was called %d times before the first Turn knew its tools", got)
	}
	close(slow.release)
	testkit.Eventually(t, "the Run to complete after the server fails", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	if request, _ := model.LastRequest(); len(serverTools(request)) != 0 {
		t.Errorf("the model was told of the tools %q of a server that failed", serverTools(request))
	}
}

// A Harness with no provider says that it has no extension, serves none of its
// routes, and does nothing for it at an admission. A Session has no servers.
func TestWithNoProviderNothingIsMounted(t *testing.T) {
	t.Parallel()
	model, release := blocked(testkit.Text("done"))
	defer release()
	r := newRig(t, model, nil)
	if status, raw := r.raw(http.MethodGet, contract.RouteStatus, nil); status != http.StatusOK || !strings.Contains(string(raw), `"extensions":[]`) {
		t.Errorf("status = %d %s, want an empty list of extensions", status, raw)
	}
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, contract.RouteMCPServers},
		{http.MethodPost, contract.RouteMCPServers},
		{http.MethodPost, path(contract.RouteMCPServer, "fix")},
		{http.MethodDelete, path(contract.RouteMCPServer, "fix")},
		{http.MethodPost, path(contract.RouteCheckMCPServer, "fix")},
	} {
		var body errorBody
		if status := r.do(route.method, route.path, nil, &body); status != http.StatusNotFound || body.Message != errNoRoute.Error() {
			t.Errorf("%s %s = %d %+v, want the 404 of an unserved route", route.method, route.path, status, body)
		}
	}
	s := r.create("")
	if got := r.serversFor(s.ID); len(got) != 0 {
		t.Errorf("the Session has the servers %+v", got)
	}
	if status, _ := r.switchServer(s.ID, "fix", true); status != http.StatusNotFound {
		t.Errorf("turning off a server that is nowhere = %d, want 404", status)
	}
	client, _ := r.h.hub.join()
	defer r.h.hub.leave(client)
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "the model call", func() bool { return len(model.Requests()) == 1 })
	if n := r.pinnedSessions(); n != 0 {
		t.Errorf("%d Sessions hold servers, want none", n)
	}
	if kinds, _ := client.drain(); slices.Contains(kinds, contract.NoticeMCPServers) {
		t.Errorf("the Clients were told of %v, want nothing of servers", kinds)
	}
}

// A provider that has the methods of ToolProvider and no other gives its tools,
// and nothing of MCP comes with it: no route, no server of a Session to see or
// switch, and no notice of MCP servers when its configuration changed.
func TestAProviderOfOtherToolsShowsNothingOfMCP(t *testing.T) {
	t.Parallel()
	servers := map[string]*fakeServer{"shelf": newFakeServer(echoTool{})}
	provider := newFakeProvider(t, servers)
	model := testkit.NewFakeModel(testkit.ToolCalls(through(t, "one", "shelf.echo", map[string]string{"text": "hi"})), testkit.Text("done"))
	r := newRig(t, nil, func(c *testConfig) {
		withModel(model)(c)
		// The embedded interface hides every method that is not in the port.
		c.ToolProvider = struct{ ToolProvider }{provider}
	})
	s := r.create(t.TempDir())
	client, _ := r.h.hub.join()
	defer r.h.hub.leave(client)
	provider.edit(servers)
	r.completes(s.ID, contract.Prompt{Text: "echo"}, 1)
	if got := toolResultText(model.Requests()[1], "one"); got != "echo: hi" {
		t.Errorf("the model read %q of the provider's tool, want its result", got)
	}
	if status := r.do(http.MethodGet, contract.RouteMCPServers, nil, nil); status != http.StatusNotFound {
		t.Errorf("the MCP servers = %d, want 404", status)
	}
	if got := r.serversFor(s.ID); len(got) != 0 {
		t.Errorf("the Session shows the MCP servers %+v, want none", got)
	}
	if status, _ := r.switchServer(s.ID, "shelf", true); status != http.StatusNotFound {
		t.Errorf("turning off what is no MCP server = %d, want 404", status)
	}
	if status, _ := r.switchServer(s.ID, "shelf", false); status != http.StatusOK {
		t.Errorf("turning on what is not off = %d, want 200", status)
	}
	if kinds, _ := client.drain(); slices.Contains(kinds, contract.NoticeMCPServers) {
		t.Errorf("the Clients were told of %v, want nothing of MCP servers", kinds)
	}
}

// pinnedSessions counts the Sessions whose Run holds servers.
func (r *rig) pinnedSessions() int {
	r.h.sessions.mu.Lock()
	defer r.h.sessions.mu.Unlock()
	pinned := 0
	for _, entry := range r.h.sessions.entries {
		if entry.inFlight != nil && entry.inFlight.mcp != nil {
			pinned++
		}
	}
	return pinned
}

// A mounted provider with no server on is read once at an admission, and the Run
// holds nothing, starts nothing and is told of nothing.
func TestAProviderWithNothingOnHoldsNothing(t *testing.T) {
	t.Parallel()
	model, release := blocked(testkit.Text("done"))
	defer release()
	off := newFakeServer(echoTool{})
	off.off = true
	r, provider := mcpRig(t, map[string]*fakeServer{"off": off}, withModel(model))
	var status contract.Status
	r.do(http.MethodGet, contract.RouteStatus, nil, &status)
	if !slices.Equal(status.Extensions, []string{contract.ExtensionMCP}) {
		t.Errorf("the extensions are %q, want the provider's", status.Extensions)
	}
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "the model call", func() bool { return len(model.Requests()) == 1 })
	if n := r.pinnedSessions(); n != 0 || len(provider.held()) != 0 {
		t.Errorf("%d Sessions and %d admissions hold servers, want none", n, len(provider.held()))
	}
	if got := provider.readCount(); got != 1 {
		t.Errorf("the admission read the servers %d times, want once", got)
	}
	if request, _ := model.LastRequest(); off.lists.Load() != 0 || len(serverTools(request)) != 0 {
		t.Errorf("a server that is off was listed %d times and tells of %q", off.lists.Load(), serverTools(request))
	}
}

// An edit of the configuration is told to the Clients by the next admission,
// once. Reading the list tells nobody: a Client reads it again on every notice.
func TestAnEditIsToldOnceAtTheNextAdmission(t *testing.T) {
	t.Parallel()
	model := testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) { return testkit.Text("done"), nil })
	r, provider := mcpRig(t, nil, withModel(model))
	s := r.create(t.TempDir())
	client, _ := r.h.hub.join()
	defer r.h.hub.leave(client)
	told := func() bool {
		kinds, _ := client.drain()
		return slices.Contains(kinds, contract.NoticeMCPServers)
	}
	provider.edit(map[string]*fakeServer{"fix": newFakeServer(echoTool{})})
	var list contract.MCPServerList
	if status := r.do(http.MethodGet, contract.RouteMCPServers, nil, &list); status != http.StatusOK || len(list.Servers) != 1 {
		t.Fatalf("list = %d %+v", status, list)
	}
	if len(r.serversFor(s.ID)) != 1 || told() {
		t.Error("the Session lacks the server, or reading the list told the Clients")
	}
	r.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	if !told() {
		t.Error("the admission did not tell the Clients of the edit")
	}
	r.completes(s.ID, contract.Prompt{Text: "second"}, 2)
	if told() {
		t.Error("an admission told the Clients of an edit they know")
	}
}

// The routes a provider mounts read a body as strictly as the Daemon's own do,
// keep the details of a failure inside, and tell the Clients of a change only.
func TestTheRoutesOfAProviderAnswerAsTheDaemonsOwn(t *testing.T) {
	t.Parallel()
	r, _ := mcpRig(t, nil, withModel(testkit.NewFakeModel()))
	client, _ := r.h.hub.join()
	defer r.h.hub.leave(client)
	for _, tc := range []struct {
		name, body string
		status     int
		says       string
	}{
		{"a change", `{"name":"web"}`, http.StatusOK, `"name":"web"`},
		{"an unknown field", `{"nme":"web"}`, http.StatusBadRequest, "nme"},
		{"trailing data", `{"name":"web"} {}`, http.StatusBadRequest, "trailing data"},
		{"more than 1 MiB", `{"name":"` + strings.Repeat("x", contract.MaxBodyBytes) + `"}`, http.StatusRequestEntityTooLarge, codeBodyTooLarge},
		{"a failure inside", `{"name":"` + brokenName + `"}`, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError)},
	} {
		rec := httptest.NewRecorder()
		r.h.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, contract.RouteMCPServers, strings.NewReader(tc.body)))
		if got := rec.Body.String(); rec.Code != tc.status || !strings.Contains(got, tc.says) || strings.Contains(got, "topsecret") {
			t.Errorf("%s = %d %s, want %d with %q", tc.name, rec.Code, got, tc.status, tc.says)
		}
		kinds, _ := client.drain()
		if got, want := slices.Contains(kinds, contract.NoticeMCPServers), tc.status == http.StatusOK; got != want {
			t.Errorf("%s: the Clients were told = %v, want %v", tc.name, got, want)
		}
	}
}
