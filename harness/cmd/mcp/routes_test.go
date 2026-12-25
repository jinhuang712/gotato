package mcp_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/cmd/mcp"
	"github.com/jinhuang712/gotato/harness/cmd/mcp/mcppool"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/offertest"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// A Client adds, checks, turns off and removes a server. Every other entry of
// the file stays, and no answer holds the value of an env or of a header.
func TestTheMCPRoutes(t *testing.T) {
	t.Parallel()
	const secret = "SECRET-VALUE-9"
	echo := serveEcho(t)
	d := newDesk(t, testkit.NewFakeModel(testkit.Text("done")),
		map[string]any{"kept": map[string]any{"command": "x", "env": map[string]string{"K": secret}}})
	ctx := t.Context()

	added, err := d.client.PutMCPServer(ctx, contract.MCPServer{Name: "web", URL: echo.url, Headers: map[string]string{"Authorization": "Bearer " + secret}})
	if err != nil || added.Kind != contract.MCPKindHTTP || added.State != contract.MCPStateIdle || !slices.Equal(added.HeaderNames, []string{"Authorization"}) {
		t.Fatalf("PutMCPServer = %+v, %v; want an idle HTTP server with its header's name", added, err)
	}
	checked, err := d.client.CheckMCPServer(ctx, "web")
	if err != nil || checked.State != contract.MCPStateConnected || len(checked.Tools) != 1 || checked.Tools[0].Name != "echo" {
		t.Errorf("CheckMCPServer = %+v, %v; want it connected with its tool", checked, err)
	}
	changed, err := d.client.ChangeMCPServer(ctx, "web", contract.ChangeMCPServer{Disabled: new(true)})
	if err != nil || changed.State != contract.MCPStateOff || !changed.Disabled {
		t.Errorf("ChangeMCPServer = %+v, %v; want it off", changed, err)
	}
	list, err := d.client.MCPServers(ctx)
	if err != nil || len(list.Servers) != 2 || list.Servers[0].Name != "kept" || list.Servers[1].Name != "web" || !list.Servers[1].Disabled {
		t.Errorf("MCPServers = %+v, %v; want kept, and web turned off", list, err)
	}
	if err := d.client.RemoveMCPServer(ctx, "web"); err != nil {
		t.Errorf("RemoveMCPServer: %v", err)
	}
	gone := d.client.RemoveMCPServer(ctx, "web")
	if !client.IsCode(gone, string(models.CodeNotFound)) {
		t.Errorf("removing it again = %v, want %s", gone, models.CodeNotFound)
	}
	_, refused := d.client.PutMCPServer(ctx, contract.MCPServer{Name: "a.b", Command: "x", Env: map[string]string{"K": secret}})
	if !client.IsCode(refused, string(models.CodeInvalidArgument)) {
		t.Errorf("a name with a dot = %v, want %s", refused, models.CodeInvalidArgument)
	}

	answers := []any{added, checked, changed, list}
	for _, err := range []error{gone, refused} {
		if err != nil {
			answers = append(answers, err.Error())
		}
	}
	if got := asJSON(t, answers); strings.Contains(got, secret) {
		t.Errorf("an answer holds the secret: %s", got)
	}
	file, err := os.ReadFile(filepath.Join(d.global, contract.MCPFile))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(file); !strings.Contains(got, secret) || !strings.Contains(got, `"kept"`) || strings.Contains(got, `"web"`) {
		t.Errorf("the file is %s, want the server that was there as it was, alone", got)
	}
}

// A server added over the routes is there for the next Run and gone for the one
// after it is turned off. The conversation is told by notices, and the tools a
// request declares stay the same.
func TestAServerComesAndGoesByTheRoutes(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		testkit.Text("hello"),
		testkit.ToolCalls(through(t, "read", "vault.word", map[string]any{})), testkit.Text("read"),
		testkit.Text("gone"), testkit.Text("fresh"),
	)
	// The server is made first, so that it outlives the desk that is connected to it.
	vault := serveVault(t)
	d := newDesk(t, model, nil)
	ctx := t.Context()
	if list, err := d.client.MCPServers(ctx); err != nil || len(list.Servers) != 0 || list.Path != filepath.Join(d.global, contract.MCPFile) {
		t.Errorf("before any server the list is %+v, %v; want it empty, with the path of the file", list, err)
	}
	session := d.session()
	d.run(session, "hello")

	if added, err := d.client.PutMCPServer(ctx, contract.MCPServer{Name: "vault", URL: vault}); err != nil || added.State != contract.MCPStateIdle {
		t.Fatalf("PutMCPServer = %+v, %v; want it idle", added, err)
	}
	d.run(session, "what is the word")
	requests := model.Requests()
	if got := offertest.OfServers(requests[1]); !slices.Equal(got, []string{"vault.word"}) {
		t.Errorf("the Run after the change is told of %q, want the new server's tool", got)
	}
	if got := resultOf(requests[2], "read"); !strings.Contains(got, vaultWord) {
		t.Errorf("the model read %q of the new server's tool, want its word", got)
	}

	if _, err := d.client.ChangeMCPServer(ctx, "vault", contract.ChangeMCPServer{Disabled: new(true)}); err != nil {
		t.Fatalf("ChangeMCPServer: %v", err)
	}
	d.run(session, "and now")
	d.run(d.session(), "hello")
	requests = model.Requests()
	if got := offertest.Notices(requests[3], "no longer: vault.word"); got != 1 || len(offertest.OfServers(requests[3])) != 0 {
		t.Errorf("the model was told %d times that the tool went, and has %q left", got, offertest.OfServers(requests[3]))
	}
	if got := offertest.Notices(requests[4], "vault"); got != 0 {
		t.Errorf("a new Session was told %d times of a server that is off", got)
	}
	declared := asJSON(t, requests[0].Tools)
	for i, request := range requests {
		if got := asJSON(t, request.Tools); got != declared {
			t.Errorf("request %d declares the tools %s, want those of the first: %s", i+1, got, declared)
		}
	}
}

// A server that is off for one Session is not even started for it; another
// Session has it, and it comes back.
func TestAnMCPServerIsOffForOneSessionAlone(t *testing.T) {
	t.Parallel()
	echo := serveEcho(t)
	model := testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) { return testkit.Text("done"), nil })
	d := newDesk(t, model, map[string]any{"fix": at(echo.url)})
	one, other := d.session(), d.session()
	turn := func(off bool) {
		t.Helper()
		servers, err := d.client.SetSessionMCPServer(t.Context(), one, contract.SetSessionMCPServer{Name: "fix", Off: off})
		if err != nil || len(servers) != 1 || servers[0].Off != off {
			t.Fatalf("SetSessionMCPServer(off %v) = %+v, %v", off, servers, err)
		}
	}
	expect := func(what, session string, connections int32, want ...string) {
		t.Helper()
		d.run(session, what)
		requests := model.Requests()
		if got := offertest.OfServers(requests[len(requests)-1]); !slices.Equal(got, want) {
			t.Errorf("%s: the model is told of %q, want %q", what, got, want)
		}
		if got := echo.opened.Load(); got != connections {
			t.Errorf("%s: the server was connected %d times, want %d", what, got, connections)
		}
	}
	turn(true)
	expect("off for the Session", one, 0)
	expect("the other Session", other, 1, "fix.echo")
	turn(false)
	expect("on again", one, 1, "fix.echo")
	servers, err := d.client.SessionMCPServers(t.Context(), one)
	if err != nil || len(servers) != 1 {
		t.Fatalf("SessionMCPServers = %+v, %v; want the one server", servers, err)
	}
	if got := servers[0]; got.Off || got.State != contract.MCPStateConnected || got.Told["echo"] == 0 {
		t.Errorf("the server is %+v, want it on and connected, with what its definition takes", got)
	}
}

// A Daemon that starts again on the same folders keeps what a Session was told
// and which server is off for it: that server is not started, the other one goes
// on in the conversation, and the request holds the one before the restart.
func TestARestartKeepsTheMCPServersOfASession(t *testing.T) {
	t.Parallel()
	off, on := serveEcho(t), serveEcho(t)
	model := testkit.NewFakeModel(testkit.Text("before"),
		testkit.ToolCalls(through(t, "call", "on.echo", map[string]string{"text": "again"})), testkit.Text("after"))
	cfg := deskConfig(t, model)
	writeServers(t, cfg.GlobalDir, map[string]any{"off": at(off.url), "on": at(on.url)})
	first := openDesk(t, cfg)
	session := first.session()
	if _, err := first.client.SetSessionMCPServer(t.Context(), session, contract.SetSessionMCPServer{Name: "off", Off: true}); err != nil {
		t.Fatalf("SetSessionMCPServer: %v", err)
	}
	first.run(session, "one")
	first.close()
	if !isClosed(on.closed) {
		t.Error("the Daemon ended and left its connection to the server open")
	}

	cfg.ToolProvider = mcp.NewToolProvider(cfg.GlobalDir)
	second := openDesk(t, cfg)
	servers, err := second.client.SessionMCPServers(t.Context(), session)
	if err != nil || len(servers) != 2 || !servers[0].Off || servers[1].Off {
		t.Errorf("after the restart the servers of the Session = %+v, %v; want the first off", servers, err)
	}
	second.run(session, "two")
	requests := model.Requests()
	for i, request := range requests {
		if got := offertest.OfServers(request); !slices.Equal(got, []string{"on.echo"}) || offertest.Notices(request, "on.echo") != 1 {
			t.Errorf("request %d tells of %q in %d notices, want on.echo in one", i+1, got, offertest.Notices(request, "on.echo"))
		}
	}
	if got := resultOf(requests[2], "call"); got != "echo: again" {
		t.Errorf("after the restart the tool answered %q", got)
	}
	before, after := requests[0], requests[1]
	if asJSON(t, after.Tools) != asJSON(t, before.Tools) || after.SystemInstructions != before.SystemInstructions ||
		asJSON(t, after.Messages[:len(before.Messages)]) != asJSON(t, before.Messages) {
		t.Error("the first request after the restart does not begin with the last one before it")
	}
	if got := off.opened.Load(); got != 0 {
		t.Errorf("the server that is off for the Session was connected %d times", got)
	}
}

// The Clients are told once of each change: of one made over a route at once,
// and of an edit of the file at the next admission or check. Reading the list
// and a refused change tell nobody.
func TestTheClientsAreToldOnceOfAChange(t *testing.T) {
	t.Parallel()
	dir, url := t.TempDir(), serveEcho(t).url
	provider := mcp.New(mcppool.Config{Dir: dir})
	t.Cleanup(func() { _ = provider.Close() })
	told := 0
	mux := http.NewServeMux()
	provider.Mount(mux, func() { told++ })
	ask := func(method, path, body string, want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		if rec.Code != want {
			t.Fatalf("%s %s = %d %s, want %d", method, path, rec.Code, rec.Body, want)
		}
	}
	// admit is an admission: it reports whether the Clients are to be told.
	admit := func() bool {
		pin, changed := provider.Pin()
		if pin != nil {
			pin.Release()
		}
		return changed
	}
	fix := strings.ReplaceAll(contract.RouteMCPServer, "{id}", "fix")
	check := strings.ReplaceAll(contract.RouteCheckMCPServer, "{id}", "fix")

	if admit() {
		t.Error("the first admission found a change")
	}
	writeServers(t, dir, map[string]any{"fix": at(url)})
	ask(http.MethodGet, contract.RouteMCPServers, "", http.StatusOK)
	if told != 0 {
		t.Errorf("reading the servers told the Clients %d times", told)
	}
	ask(http.MethodPost, check, "", http.StatusOK)
	if told != 1 || admit() {
		t.Errorf("a check that connected the server of an edit told the Clients %d times, want once and no admission after it", told)
	}
	told = 0
	writeServers(t, dir, map[string]any{"fix": at(url), "other": at(url)})
	ask(http.MethodGet, contract.RouteMCPServers, "", http.StatusOK)
	if told != 0 {
		t.Errorf("reading the servers told the Clients %d times", told)
	}
	if first, second := admit(), admit(); !first || second {
		t.Errorf("the edit was found by the next admission = %v and by the one after = %v, want the next alone", first, second)
	}

	ask(http.MethodPost, contract.RouteMCPServers, asJSON(t, contract.MCPServer{Name: "more", URL: url}), http.StatusOK)
	ask(http.MethodPost, fix, `{"disabled":true}`, http.StatusOK)
	ask(http.MethodDelete, fix, "", http.StatusNoContent)
	if told != 3 {
		t.Errorf("three changes told the Clients %d times", told)
	}
	ask(http.MethodDelete, fix, "", http.StatusNotFound)
	ask(http.MethodPost, contract.RouteMCPServers, `{"name":"a.b","command":"x"}`, http.StatusBadRequest)
	if told != 3 {
		t.Error("a refused change told the Clients")
	}
	if admit() {
		t.Error("an admission found a change the Clients know of")
	}
}

// A check tells the Clients once of what it changed or found: the server that
// connected or failed, an edit of the file, or both together. A second check
// that finds the same tells nobody.
func TestACheckTellsTheClientsOnceOfWhatItFound(t *testing.T) {
	t.Parallel()
	url := serveEcho(t).url
	off := map[string]any{"url": url, "disabled": true}
	bad := map[string]any{"command": filepath.Join(t.TempDir(), "no-such-server")}
	for _, tc := range []struct {
		name string
		// before are the servers the Clients know, and edit those of an edit
		// they do not, nil for none.
		before, edit map[string]any
		status       int
		state        contract.MCPState
	}{
		{"an idle server connects", map[string]any{"fix": at(url)}, nil, http.StatusOK, contract.MCPStateConnected},
		{"a server fails", map[string]any{"fix": bad}, nil, http.StatusOK, contract.MCPStateFailed},
		{"an edit beside a server that is off", map[string]any{"fix": off}, map[string]any{"fix": off, "more": at(url)}, http.StatusOK, contract.MCPStateOff},
		{"an edit that turns the server off", map[string]any{"fix": at(url)}, map[string]any{"fix": off}, http.StatusOK, contract.MCPStateOff},
		{"an edit of the server that connects", map[string]any{"fix": bad}, map[string]any{"fix": at(url)}, http.StatusOK, contract.MCPStateConnected},
		{"an edit that takes the server out", map[string]any{"fix": at(url)}, map[string]any{}, http.StatusNotFound, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			provider := mcp.New(mcppool.Config{Dir: dir})
			t.Cleanup(func() { _ = provider.Close() })
			var told atomic.Int32
			mux := http.NewServeMux()
			provider.Mount(mux, func() {
				// A Client that is told reads the list again.
				provider.Servers()
				told.Add(1)
			})
			writeServers(t, dir, tc.before)
			provider.Servers()
			if tc.edit != nil {
				writeServers(t, dir, tc.edit)
			}
			for i, want := range []int32{1, 0} {
				told.Store(0)
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, strings.ReplaceAll(contract.RouteCheckMCPServer, "{id}", "fix"), http.NoBody))
				if says := `"state":"` + string(tc.state) + `"`; rec.Code != tc.status || tc.state != "" && !strings.Contains(rec.Body.String(), says) {
					t.Fatalf("check %d = %d %s, want %d with %s", i+1, rec.Code, rec.Body, tc.status, says)
				}
				if got := told.Load(); got != want {
					t.Errorf("check %d told the Clients %d times, want %d", i+1, got, want)
				}
			}
			if pin, changed := provider.Pin(); changed {
				t.Error("the next admission tells the Clients again")
			} else if pin != nil {
				pin.Release()
			}
		})
	}
}

// The stream of a Daemon's notices tells of a check that connected or failed a
// server or found an edit, and not of a read of the list, whatever it finds.
func TestADaemonTellsOfAServerThatWasChecked(t *testing.T) {
	t.Parallel()
	echo := at(serveEcho(t).url)
	off := map[string]any{"url": echo["url"], "disabled": true}
	servers := map[string]any{"fix": echo, "off": off, "bad": map[string]any{"command": filepath.Join(t.TempDir(), "no-such-server")}}
	d := newDesk(t, testkit.NewFakeModel(testkit.Text("done")), servers)
	list := func() error {
		_, err := d.client.MCPServers(t.Context())
		return err
	}
	check := func(name string) func() error {
		return func() error {
			_, err := d.client.CheckMCPServer(t.Context(), name)
			return err
		}
	}
	edit := func(name string) {
		servers[name] = off
		writeServers(t, d.global, servers)
	}
	if err := list(); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		what string
		edit string // a server an edit adds first, "" for none
		do   func() error
		want bool
	}{
		{"a check that connects", "", check("fix"), true},
		{"a check of the connected server", "", check("fix"), false},
		{"a check that fails", "", check("bad"), true},
		{"a check of a server that is off", "", check("off"), false},
		{"a check of a server that is off after an edit", "one", check("off"), true},
		{"a read of the list after an edit", "two", list, false},
		{"a second read", "", list, false},
	} {
		if step.edit != "" {
			edit(step.edit)
		}
		if got := d.tells(step.do); got != step.want {
			t.Errorf("%s told the Clients = %v, want %v", step.what, got, step.want)
		}
	}
}

// tells reports whether the Daemon sends its Clients a notice of the MCP servers
// for what do does. A new Workspace ends the wait: it has one notice, sent before
// its route answers, and a batch holds that one after those of the servers.
func (d *desk) tells(do func() error) bool {
	d.t.Helper()
	ctx, cancel := context.WithTimeout(d.t.Context(), testkit.HangLimit)
	defer cancel()
	notices, err := d.client.Notices(ctx)
	if err != nil {
		d.t.Fatalf("Notices: %v", err)
	}
	defer func() { _ = notices.Close() }()
	if err := do(); err != nil {
		d.t.Fatal(err)
	}
	if _, err := d.client.NewWorkspace(ctx, contract.NewWorkspace{Name: "end"}); err != nil {
		d.t.Fatalf("NewWorkspace: %v", err)
	}
	told := false
	for {
		notice, err := notices.Next(ctx)
		if err != nil {
			d.t.Fatalf("the notices ended before that of the Workspace: %v", err)
		}
		if notice.Kind == contract.NoticeWorkspaces {
			return told
		}
		told = told || notice.Kind == contract.NoticeMCPServers
	}
}
