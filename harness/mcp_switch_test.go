package harness

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// serversFor asks for the MCP servers of a Session, by name.
func (r *rig) serversFor(id string) map[string]contract.SessionMCPServer {
	r.t.Helper()
	var list contract.SessionMCPServerList
	if status := r.do(http.MethodGet, sessionServersRoute(id), nil, &list); status != http.StatusOK {
		r.t.Fatalf("the servers of %s = %d", id, status)
	}
	return serversByName(list)
}

// switchServer turns a server off or on for a Session.
func (r *rig) switchServer(id, name string, off bool) (int, map[string]contract.SessionMCPServer) {
	r.t.Helper()
	var list contract.SessionMCPServerList
	status := r.do(http.MethodPost, sessionServersRoute(id), contract.SetSessionMCPServer{Name: name, Off: off}, &list)
	return status, serversByName(list)
}

func sessionServersRoute(id string) string {
	return strings.ReplaceAll(contract.RouteSessionMCPServers, "{id}", id)
}

func serversByName(list contract.SessionMCPServerList) map[string]contract.SessionMCPServer {
	out := map[string]contract.SessionMCPServer{}
	for _, server := range list.Servers {
		out[server.Name] = server
	}
	return out
}

// A server that is off for a Session leaves its next request, and is not even
// asked for its tools; no other Session loses it, and it comes back.
func TestAServerIsOffForOneSessionAlone(t *testing.T) {
	t.Parallel()
	fix, more := newMCPEcho(t), newMCPEcho(t)
	model := testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) { return testkit.Text("done"), nil })
	r, _ := mcpRig(t, map[string]any{"fix": map[string]any{"url": fix.url}, "more": map[string]any{"url": more.url}}, withModel(model))
	one, other := r.create(t.TempDir()), r.create(t.TempDir())
	if status, servers := r.switchServer(one.ID, "fix", true); status != http.StatusOK || !servers["fix"].Off || servers["more"].Off {
		t.Fatalf("turning fix off = %d and %+v", status, servers)
	}
	expect := func(what, id string, nth int, want ...string) {
		t.Helper()
		r.completes(id, contract.Prompt{Text: what}, nth)
		if got := serverTools(lastOfAll(model)); !slices.Equal(got, want) {
			t.Errorf("%s: the model is told of %q, want %q", what, got, want)
		}
	}
	expect("off before the first Run", one.ID, 1, "more.echo")
	if fix.sessions() != 0 {
		t.Error("a server that is off was started")
	}
	expect("the other Session", other.ID, 1, "fix.echo", "more.echo")
	r.switchServer(one.ID, "fix", false)
	expect("on again", one.ID, 2, "fix.echo", "more.echo")
	r.switchServer(one.ID, "more", true)
	expect("off after it was told of", one.ID, 3, "fix.echo")
	if got := offerNotices(lastOfAll(model), "no longer: more.echo"); got != 1 {
		t.Errorf("the model was told %d times that more.echo went, want once", got)
	}
	servers := r.serversFor(one.ID)
	if !servers["more"].Off || servers["fix"].Off || servers["more"].Disabled {
		t.Errorf("the servers of the Session = %+v", servers)
	}
	// What the model read of a server stays in its context after the switch.
	if fixed, gone := servers["fix"].Told["echo"], servers["more"].Told["echo"]; fixed == 0 || gone == 0 {
		t.Errorf("the definitions take %d and %d tokens, want some of both", fixed, gone)
	}
	if r.serversFor(other.ID)["more"].Off {
		t.Error("the other Session lost the server too")
	}
}

// The switch works while a Run goes: its next Turn has not the tools of a
// server turned off, and has those of one turned on.
func TestAServerIsSwitchedWhileARunGoes(t *testing.T) {
	t.Parallel()
	url := func() map[string]any { return map[string]any{"url": newMCPEcho(t).url} }
	var r *rig
	var id string
	model := testkit.NewFuncModel(func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		switch len(testkit.ToolResults(req)) {
		case 0:
			r.switchServer(id, "fix", true)
			r.switchServer(id, "late", false)
			return testkit.ToolCalls(models.ToolCall{ID: "look", ToolID: "probe", Arguments: []byte(`{}`)}), nil
		case 1:
			return testkit.ToolCalls(through(t, "gone", "fix.echo", map[string]any{"text": "gone"}), through(t, "came", "late.echo", map[string]any{"text": "here"})), nil
		}
		return testkit.Text("done"), nil
	})
	r, _ = mcpRig(t, map[string]any{"fix": url(), "late": url()}, withModel(model))
	id = r.create(t.TempDir()).ID
	r.switchServer(id, "late", true)
	r.completes(id, contract.Prompt{Text: "go"}, 1)
	requests := model.Requests()
	if got := serverTools(requests[0]); !slices.Equal(got, []string{"fix.echo"}) {
		t.Errorf("the first Turn tells of %q", got)
	}
	if got := serverTools(requests[1]); !slices.Equal(got, []string{"late.echo"}) {
		t.Errorf("the Turn after the switch tells of %q", got)
	}
	last := requests[len(requests)-1]
	if got := toolResultError(last, "gone"); got == "" || strings.HasPrefix(got, "echo:") {
		t.Errorf("a call of a tool that is off answered %q, want a failure", got)
	}
	if got := toolResultText(last, "came"); got != "echo: here" {
		t.Errorf("a call of a tool that was turned on answered %q", got)
	}
	for i, next := range requests[1:] {
		checkGrows(t, "a request after a switch", requests[i], next)
	}
}

// A fork and a helper have the servers of the Session they come from, and
// another Daemon reads the switch from the store.
func TestTheSwitchOfAServerIsKept(t *testing.T) {
	t.Parallel()
	servers := map[string]any{"fix": map[string]any{"url": newMCPEcho(t).url}}
	model := testkit.NewFuncModel(func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		if strings.Contains(testkit.UserText(req), "delegate") && len(testkit.ToolResults(req)) == 0 {
			return testkit.ToolCalls(spawnOf(t, "c1", contract.SpawnArgs{Prompt: "help", Mode: contract.SpawnModeNotify})), nil
		}
		return testkit.Text("done"), nil
	})
	r, _ := mcpRig(t, servers, withModel(model))
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	r.switchServer(s.ID, "fix", true)
	if !r.serversFor(r.fork(s.ID, "").ID)["fix"].Off || !r.serversFor(r.fork(s.ID, "first").ID)["fix"].Off {
		t.Error("a fork has the server that is off")
	}
	r.completes(s.ID, contract.Prompt{Text: "delegate"}, 2)
	helpers := r.helpersOf(s.ID)
	if len(helpers) != 1 || !r.serversFor(helpers[0].ID)["fix"].Off {
		t.Errorf("of the helpers %+v one has the server that is off", helpers)
	}
	if got := r.session(s.ID); got.Metadata[contract.SessionMCPOff] != "" || !slices.Equal(got.MCPOff, []string{"fix"}) {
		t.Errorf("the Session is listed with %v off and the metadata %v", got.MCPOff, got.Metadata)
	}
	r.h.mu.Lock()
	delete(r.h.sessions, s.ID)
	r.h.mu.Unlock()
	if !r.serversFor(s.ID)["fix"].Off {
		t.Error("the switch is not in the store")
	}
}

func TestTheSwitchOfAServerRefuses(t *testing.T) {
	t.Parallel()
	r, global := mcpRig(t, map[string]any{"fix": map[string]any{"url": newMCPEcho(t).url}}, withModel(testkit.NewFakeModel()))
	s := r.create("")
	if status, _ := r.switchServer(s.ID, "none", true); status != http.StatusNotFound {
		t.Errorf("an unknown server = %d", status)
	}
	if status := r.do(http.MethodGet, sessionServersRoute("missing"), nil, nil); status != http.StatusNotFound {
		t.Errorf("the servers of an unknown Session = %d", status)
	}
	if status, _ := r.switchServer("missing", "fix", true); status != http.StatusNotFound {
		t.Errorf("an unknown Session = %d", status)
	}
	r.switchServer(s.ID, "fix", true)
	writeMCPServers(t, global, map[string]any{})
	if status, servers := r.switchServer(s.ID, "fix", false); status != http.StatusOK || len(servers) != 0 {
		t.Errorf("turning on a server that left the file = %d and %+v", status, servers)
	}
	none := newRig(t, testkit.NewFakeModel(), func(*testConfig) {})
	if got := none.serversFor(none.create("").ID); len(got) != 0 {
		t.Errorf("with no MCP servers a Session has %+v", got)
	}
}
