package mcppool

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// The environment that makes the test binary a stdio MCP server: serverEnv
// turns it on, logEnv names the file it notes its start and its exit in, and
// tagEnv is a word its echo tool answers with, so a test tells two
// definitions apart.
const (
	serverEnv = "GOTATO_MCPPOOL_SERVER"
	logEnv    = "GOTATO_MCPPOOL_LOG"
	tagEnv    = "GOTATO_MCPPOOL_TAG"
)

// waitFor is how long a test polls for a state before it fails.
const waitFor = 5 * time.Second

// TestMain lets the test binary be the stdio MCP server of the tests.
func TestMain(m *testing.M) {
	if os.Getenv(serverEnv) != "" {
		note("start")
		err := echoServer(os.Getenv(tagEnv)).Run(context.Background(), &sdk.StdioTransport{})
		note("exit")
		if err != nil {
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

// note appends a line to the server's log.
func note(line string) {
	f, err := os.OpenFile(os.Getenv(logEnv), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.WriteString(line + "\n")
	_ = f.Close()
}

// current is what a Run would be given now, held by nothing.
func current(p *Pool) (sets []models.ToolSet) {
	_ = p.sync(nil, func(error) { sets = toolSetsOf(p.liveLocked()) })
	return sets
}

// echoServer is an MCP server with one tool, echo, that answers with its text
// and tag.
func echoServer(tag string) *sdk.Server {
	server := sdk.NewServer(&sdk.Implementation{Name: "echo", Version: "1"}, &sdk.ServerOptions{Instructions: tag})
	schema := map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}}
	server.AddTool(&sdk.Tool{Name: "echo", Description: "Echo the text.\nMore words.", Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}, InputSchema: schema},
		func(_ context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			var args struct {
				Text string `json:"text"`
			}
			_ = json.Unmarshal(req.Params.Arguments, &args)
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "echo: " + args.Text + " (" + tag + ")"}}}, nil
		})
	return server
}

// stdio is the entry of a stdio server run by the test binary, which notes
// its start and exit in log.
func stdio(tag, log string) map[string]any {
	return map[string]any{
		"command": os.Args[0],
		"args":    []string{"-test.run=^$"},
		"env":     map[string]string{serverEnv: "1", logEnv: log, tagEnv: tag},
	}
}

// writeServers writes the file with these servers.
func writeServers(t *testing.T, dir string, servers map[string]any) {
	t.Helper()
	writeRaw(t, dir, map[string]any{"mcpServers": servers})
}

// writeRaw writes doc as the file.
func writeRaw(t *testing.T, dir string, doc any) {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, contract.MCPFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// lines counts the lines of a server's log that say what.
func lines(t *testing.T, log, what string) int {
	t.Helper()
	raw, err := os.ReadFile(log)
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(raw), what+"\n")
}

// newPool is a Pool over dir, closed when the test ends.
func newPool(t *testing.T, dir string) *Pool {
	t.Helper()
	p := New(Config{Dir: dir})
	t.Cleanup(func() { _ = p.Close() })
	return p
}

// admit is a Run's admission: it returns the ToolSets it pinned and the
// release of the pin.
func admit(p *Pool) ([]models.ToolSet, func()) {
	sets, release := p.Pin()
	return sets, release
}

// named finds the ToolSet of a server among sets.
func named(t *testing.T, sets []models.ToolSet, name string) models.ToolSet {
	t.Helper()
	for _, set := range sets {
		if set.Spec().Name == name {
			return set
		}
	}
	t.Fatalf("no ToolSet %s among %d", name, len(sets))
	return nil
}

// echo calls the echo tool of set with text and returns its answer, or the
// error.
func echo(set models.ToolSet, text string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), waitFor)
	defer cancel()
	tools, err := set.Tools(ctx)
	if err != nil {
		return "", err
	}
	for _, tool := range tools {
		if tool.Spec().ID != "echo" {
			continue
		}
		args, _ := json.Marshal(map[string]string{"text": text})
		result, err := tool.Execute(ctx, models.ToolUse{CallID: "c1", ToolID: "echo", Arguments: args}, nil)
		if err != nil {
			return "", err
		}
		if result.Status != models.ToolResultStatusOK {
			return "", errors.New(models.TextOf(models.Message{Parts: result.Content}))
		}
		return models.TextOf(models.Message{Parts: result.Content}), nil
	}
	return "", errors.New("no echo tool")
}

// mustEcho calls echo and fails the test on an error.
func mustEcho(t *testing.T, set models.ToolSet, text string) string {
	t.Helper()
	got, err := echo(set, text)
	if err != nil {
		t.Fatalf("echo %q: %v", text, err)
	}
	return got
}

// eventually fails the test when ok does not hold within waitFor.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitFor)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// info finds one server in the list.
func info(t *testing.T, p *Pool, name string) contract.MCPServerInfo {
	t.Helper()
	for _, s := range p.List().Servers {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no server %s in the list", name)
	return contract.MCPServerInfo{}
}

// Two Runs share one server: one more Run starts no process.
func TestTwoRunsShareOneProcess(t *testing.T) {
	dir, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	writeServers(t, dir, map[string]any{"fix": stdio("a", log)})
	p := newPool(t, dir)
	first, release := admit(p)
	if got := mustEcho(t, named(t, first, "fix"), "one"); got != "echo: one (a)" {
		t.Errorf("first echo = %q", got)
	}
	second, releaseSecond := admit(p)
	if named(t, first, "fix") != named(t, second, "fix") {
		t.Error("a second Run got another ToolSet of the same server")
	}
	mustEcho(t, named(t, second, "fix"), "two")
	if got := lines(t, log, "start"); got != 1 {
		t.Errorf("the server started %d times, want 1", got)
	}
	release()
	releaseSecond()
	if got := info(t, p, "fix"); got.State != contract.MCPStateConnected || len(got.Tools) != 1 || got.Tools[0].Description != "Echo the text." {
		t.Errorf("info = %+v, want connected with its one tool", got)
	}
}

// A changed definition counts at the next Run; the Run in flight keeps the
// old connection, which closes only after it settles.
func TestChangedServerCountsAtTheNextRun(t *testing.T) {
	dir, oldLog, newLog := t.TempDir(), filepath.Join(t.TempDir(), "old"), filepath.Join(t.TempDir(), "new")
	old := stdio("old", oldLog)
	old["disabledTools"] = []string{"echo"}
	writeServers(t, dir, map[string]any{"fix": old})
	p := newPool(t, dir)
	off, releaseOff := p.Pin()
	if tools, err := named(t, off, "fix").Tools(t.Context()); err != nil || len(tools) != 0 {
		t.Fatalf("initial tools = %v, %v, want none", tools, err)
	}
	delete(old, "disabledTools")
	writeServers(t, dir, map[string]any{"fix": old})
	before, release := p.Pin()
	mustEcho(t, named(t, before, "fix"), "x")

	writeServers(t, dir, map[string]any{"fix": stdio("new", newLog)})
	after, releaseAfter := p.Pin()
	defer releaseAfter()
	releaseOff()
	if got := mustEcho(t, named(t, after, "fix"), "y"); got != "echo: y (new)" {
		t.Errorf("the next Run's echo = %q, want the new definition's", got)
	}
	if got := mustEcho(t, named(t, before, "fix"), "z"); got != "echo: z (old)" {
		t.Errorf("the Run in flight's echo = %q, want the old definition's", got)
	}
	if got := lines(t, oldLog, "exit"); got != 0 {
		t.Fatalf("the old server exited while a Run held it")
	}
	release()
	eventually(t, "the old server's exit", func() bool { return lines(t, oldLog, "exit") == 1 })
	if _, err := echo(named(t, before, "fix"), "late"); err == nil {
		t.Error("a retired server still answered after its last Run settled")
	}
	if got := lines(t, oldLog, "start"); got != 1 {
		t.Errorf("the retired server started %d times, want 1", got)
	}
}

// A Run holds the servers it was given and no other: one added while it is in
// flight closes as soon as it is removed again.
func TestServerAddedDuringARunIsNotHeldByIt(t *testing.T) {
	dir, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	writeServers(t, dir, map[string]any{})
	p := newPool(t, dir)
	_, release := admit(p)
	defer release()
	writeServers(t, dir, map[string]any{"late": stdio("late", log)})
	late := named(t, current(p), "late")
	mustEcho(t, late, "1")
	writeServers(t, dir, map[string]any{})
	if sets := current(p); len(sets) != 0 {
		t.Errorf("a removed server is still given: %d ToolSets", len(sets))
	}
	eventually(t, "the removed server's exit", func() bool { return lines(t, log, "exit") == 1 })
	if _, err := echo(late, "2"); err == nil {
		t.Error("a removed server that no Run holds still answered")
	}
}

// A server whose definition did not change keeps its process when another
// entry changes.
func TestUnchangedServerIsNotRestarted(t *testing.T) {
	dir, logA, logB := t.TempDir(), filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	writeServers(t, dir, map[string]any{"a": stdio("a", logA), "b": stdio("b", logB)})
	p := newPool(t, dir)
	before, release := admit(p)
	mustEcho(t, named(t, before, "a"), "1")
	release()
	writeServers(t, dir, map[string]any{"a": stdio("a", logA), "b": stdio("b2", logB)})
	after, release := admit(p)
	defer release()
	if named(t, before, "a") != named(t, after, "a") {
		t.Error("the unchanged server got a new ToolSet")
	}
	mustEcho(t, named(t, after, "a"), "2")
	if starts, exits := lines(t, logA, "start"), lines(t, logA, "exit"); starts != 1 || exits != 0 {
		t.Errorf("the unchanged server started %d times and exited %d, want 1 and 0", starts, exits)
	}
}

// A server that fails to start fails no Run, and shows failed with its error.
func TestFailingServerFailsNoRun(t *testing.T) {
	dir, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	writeServers(t, dir, map[string]any{"bad": map[string]any{"command": filepath.Join(dir, "no-such-server")}, "fix": stdio("a", log)})
	p := newPool(t, dir)
	sets, release := admit(p)
	defer release()
	options := []core.SessionOption{core.WithModel(testkit.NewFakeModel(testkit.Text("done")))}
	for _, set := range sets {
		options = append(options, core.WithToolSet(set))
	}
	ctx, cancel := context.WithTimeout(context.Background(), waitFor)
	defer cancel()
	session, err := core.NewSession(ctx, options...)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	result, err := session.Prompt(ctx, models.UserMessage("hi"))
	if err != nil || result.Status != core.RunStatusCompleted {
		t.Fatalf("the Run = %v, %v; want completed", result.Status, err)
	}
	mustEcho(t, named(t, sets, "fix"), "still")
	bad := info(t, p, "bad")
	if bad.State != contract.MCPStateFailed || bad.Error == "" {
		t.Errorf("bad = %+v, want failed with its error", bad)
	}
	checked, err := p.Check(ctx, "bad")
	if err != nil || checked.State != contract.MCPStateFailed || checked.Error == "" {
		t.Errorf("Check(bad) = %+v, %v; want failed with its error", checked, err)
	}
}

// A disabled server gives no tools and starts no process, not even when
// checked.
func TestDisabledServerGivesNoTools(t *testing.T) {
	dir, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	entry := stdio("a", log)
	entry["disabled"] = true
	writeServers(t, dir, map[string]any{"off": entry})
	p := newPool(t, dir)
	if sets := current(p); len(sets) != 0 {
		t.Errorf("a disabled server gave %d ToolSets", len(sets))
	}
	if got := info(t, p, "off"); got.State != contract.MCPStateOff || !got.Disabled {
		t.Errorf("off = %+v, want off", got)
	}
	checked, err := p.Check(context.Background(), "off")
	if err != nil || checked.State != contract.MCPStateOff {
		t.Errorf("Check(off) = %+v, %v; want off", checked, err)
	}
	if got := lines(t, log, "start"); got != 0 {
		t.Errorf("a disabled server started %d times", got)
	}
}

// A server no Run held for the grace period stops, and the next Run starts it
// again; a server a Run holds does not stop.
func TestIdleServerStopsAndStartsAgain(t *testing.T) {
	dir, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	writeServers(t, dir, map[string]any{"fix": stdio("a", log)})
	p := newPool(t, dir)
	p.grace = 50 * time.Millisecond
	sets, release := admit(p)
	mustEcho(t, named(t, sets, "fix"), "1")
	time.Sleep(4 * p.grace)
	if got := lines(t, log, "exit"); got != 0 {
		t.Fatal("a server a Run holds stopped")
	}
	release()
	eventually(t, "the idle stop", func() bool { return lines(t, log, "exit") == 1 })
	if got := info(t, p, "fix"); got.State != contract.MCPStateIdle || len(got.Tools) != 1 {
		t.Errorf("after the idle stop = %+v, want idle with its tools known", got)
	}
	again, release := admit(p)
	defer release()
	mustEcho(t, named(t, again, "fix"), "2")
	if got := lines(t, log, "start"); got != 2 {
		t.Errorf("the server started %d times, want 2", got)
	}
}

// TestDiscoveryKeepsServerDescription checks the first discovery and an idle restart.
func TestDiscoveryKeepsServerDescription(t *testing.T) {
	const description = "Echo any text, with a suffix."
	echoed := models.ToolSpec{ID: "fix.echo", Description: "Echo the text.\nMore words.", InputSchema: json.RawMessage(`{"properties":{"text":{"type":"string"}},"type":"object"}`)}
	wantTokens := (len(core.ToolDefinition(echoed)) + bytesPerToken - 1) / bytesPerToken
	for _, discovery := range []string{"Tools", "Check"} {
		t.Run(discovery, func(t *testing.T) {
			var upstream atomic.Pointer[sdk.Server]
			upstream.Store(echoServer(description))
			httpServer := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server {
				return upstream.Load()
			}, nil))
			t.Cleanup(httpServer.Close)
			dir := t.TempDir()
			writeServers(t, dir, map[string]any{"fix": map[string]string{"url": httpServer.URL}})
			p := newPool(t, dir)
			p.grace = 10 * time.Millisecond
			sets, release := admit(p)
			t.Cleanup(release)
			set := named(t, sets, "fix")
			switch discovery {
			case "Tools":
				if _, err := set.Tools(t.Context()); err != nil {
					t.Fatal(err)
				}
			case "Check":
				got, err := p.Check(t.Context(), "fix")
				if err != nil {
					t.Fatal(err)
				}
				if got.Tokens != wantTokens {
					t.Errorf("Check tokens = %d, want %d", got.Tokens, wantTokens)
				}
			}
			if got := info(t, p, "fix").Tokens; got != wantTokens {
				t.Errorf("List tokens = %d, want %d", got, wantTokens)
			}

			if discovery == "Tools" {
				if got := set.Spec().Description; got != description {
					t.Errorf("description after Tools = %q, want %q", got, description)
				}
			}

			release()
			eventually(t, "the idle stop", func() bool { return info(t, p, "fix").State == contract.MCPStateIdle })
			if got := set.Spec().Description; got != description {
				t.Errorf("description after the idle stop = %q, want %q", got, description)
			}
			if got := info(t, p, "fix").Tokens; got != wantTokens {
				t.Errorf("List tokens after the idle stop = %d, want %d", got, wantTokens)
			}

			upstream.Store(echoServer("Different instructions after reconnect."))
			again, release := admit(p)
			defer release()
			set = named(t, again, "fix")
			if _, err := set.Tools(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got := set.Spec().Description; got != description {
				t.Errorf("description after reconnect = %q, want %q", got, description)
			}
		})
	}
}

type memoryMCPStore struct {
	mu      sync.Mutex
	servers map[string]contract.MCPServer
	loadErr error
}

func (s *memoryMCPStore) Load() (map[string]contract.MCPServer, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loadErr != nil {
		return nil, nil, s.loadErr
	}
	out := make(map[string]contract.MCPServer, len(s.servers))
	for k, v := range s.servers {
		out[k] = cloneServer(v)
	}
	return out, nil, nil
}

func (s *memoryMCPStore) Put(srv contract.MCPServer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.servers == nil {
		s.servers = map[string]contract.MCPServer{}
	}
	s.servers[srv.Name] = cloneServer(srv)
	return nil
}

func (s *memoryMCPStore) Change(name string, c contract.ChangeMCPServer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	srv, ok := s.servers[name]
	if !ok {
		return ErrNotFound
	}
	srv = cloneServer(srv)
	if c.Disabled != nil {
		srv.Disabled = *c.Disabled
	}
	for tool, on := range c.Tools {
		srv.DisabledTools = slices.DeleteFunc(srv.DisabledTools, func(n string) bool { return n == tool })
		if !on {
			srv.DisabledTools = append(srv.DisabledTools, tool)
		}
	}
	s.servers[name] = srv
	return nil
}

func (s *memoryMCPStore) Remove(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.servers[name]; !ok {
		return ErrNotFound
	}
	delete(s.servers, name)
	return nil
}

// A Pool backed by Config.Store runs without any local Dir or mcp.json,
// serving live HTTP MCP tools, toggling tools between Runs, and removing
// servers cleanly.
func TestPoolWithCustomStore(t *testing.T) {
	srv := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return echoServer("db-backed") }, nil))
	t.Cleanup(srv.Close)

	st := &memoryMCPStore{}
	p := New(Config{Store: st})
	t.Cleanup(func() { _ = p.Close() })

	added, err := p.Put(contract.MCPServer{Name: "remote", URL: srv.URL})
	if err != nil || added.Name != "remote" || added.Kind != contract.MCPKindHTTP {
		t.Fatalf("Put = %+v, %v", added, err)
	}
	if list := p.List(); list.Path != "" || len(list.Servers) != 1 {
		t.Fatalf("List = %+v, want empty Path and 1 server", list)
	}
	sets, release := p.Pin()
	if len(sets) != 1 {
		t.Fatalf("Pin = %d sets, want 1", len(sets))
	}
	tools, err := sets[0].Tools(t.Context())
	if err != nil || len(tools) != 1 || tools[0].Spec().ID != "echo" {
		t.Fatalf("Tools = %v, %v", tools, err)
	}
	release()

	disabled := true
	if _, err := p.Change("remote", contract.ChangeMCPServer{Disabled: &disabled}); err != nil {
		t.Fatalf("Change = %v", err)
	}
	if off := current(p); len(off) != 0 {
		t.Fatalf("after disable: %d sets", len(off))
	}
	if err := p.Remove("remote"); err != nil {
		t.Fatalf("Remove = %v", err)
	}
	if list := p.List(); len(list.Servers) != 0 {
		t.Fatalf("after remove: %+v", list)
	}
}

// aliasingMCPStore intentionally returns shared slice/map backing arrays from
// Load and mutates them in place on Change to verify Pool deep-copies every
// snapshot at the Store boundary.
type aliasingMCPStore struct {
	mu      sync.Mutex
	servers map[string]contract.MCPServer
}

func (s *aliasingMCPStore) Load() (map[string]contract.MCPServer, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.servers), nil, nil
}

func (s *aliasingMCPStore) Put(srv contract.MCPServer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.servers == nil {
		s.servers = map[string]contract.MCPServer{}
	}
	s.servers[srv.Name] = srv
	return nil
}

func (s *aliasingMCPStore) Change(name string, c contract.ChangeMCPServer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	srv := s.servers[name]
	for tool, on := range c.Tools {
		if !on && len(srv.DisabledTools) > 0 {
			srv.DisabledTools[0] = tool
		} else if !on {
			srv.DisabledTools = append(srv.DisabledTools, tool)
		}
	}
	s.servers[name] = srv
	return nil
}

func (s *aliasingMCPStore) Remove(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.servers, name)
	return nil
}

// Deep-copying Store snapshots isolates pinned Runs from concurrent in-place
// Store mutations (no visibility leak and no data race under -race).
func TestPoolStoreSnapshotIsolationUnderRace(t *testing.T) {
	srv := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return echoServer("iso") }, nil))
	t.Cleanup(srv.Close)

	st := &aliasingMCPStore{}
	p := New(Config{Store: st})
	t.Cleanup(func() { _ = p.Close() })

	if _, err := p.Put(contract.MCPServer{Name: "remote", URL: srv.URL, DisabledTools: []string{"other"}}); err != nil {
		t.Fatal(err)
	}
	pinned, release := p.Pin()
	defer release()

	var wg sync.WaitGroup
	wg.Go(func() {
		for range 10 {
			_, _ = p.Change("remote", contract.ChangeMCPServer{Tools: map[string]bool{"echo": false}})
		}
	})
	for range 10 {
		tools, err := pinned[0].Tools(t.Context())
		if err != nil || len(tools) != 1 || tools[0].Spec().ID != "echo" {
			t.Fatalf("pinned Run saw mutated disabled tools: %v, %v", tools, err)
		}
	}
	wg.Wait()
}

// Transient Store.Load failures preserve live servers, sanitize internal
// backend errors in Problems, and propagate reload errors on Put/Change instead
// of returning a misleading ErrNotFound.
func TestPoolStoreLoadFailurePreservesLiveServersAndSanitizesError(t *testing.T) {
	srv := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return echoServer("resilient") }, nil))
	t.Cleanup(srv.Close)

	st := &memoryMCPStore{}
	p := New(Config{Store: st})
	t.Cleanup(func() { _ = p.Close() })

	if _, err := p.Put(contract.MCPServer{Name: "remote", URL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	before := current(p)
	if len(before) != 1 {
		t.Fatalf("before the outage: %d sets, want 1", len(before))
	}

	st.mu.Lock()
	st.loadErr = errors.New("postgres://admin:topsecret@db.internal:5432 refused")
	st.mu.Unlock()

	if during := current(p); !slices.Equal(during, before) {
		t.Fatalf("the outage changed the live servers: %d sets, was %d", len(during), len(before))
	}
	list := p.List()
	if len(list.Servers) != 1 || len(list.Problems) != 1 || list.Problems[0] != "mcp store is unavailable" {
		t.Fatalf("List during outage = %+v, want 1 kept server and sanitized problem", list)
	}
	if strings.Contains(strings.Join(list.Problems, " "), "topsecret") || strings.Contains(strings.Join(list.Problems, " "), "db.internal") {
		t.Fatalf("List leaked raw backend error: %v", list.Problems)
	}
	if _, err := p.Put(contract.MCPServer{Name: "second", URL: srv.URL}); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("Put during load outage = %v, want non-ErrNotFound reload error", err)
	}

	st.mu.Lock()
	st.loadErr = nil
	st.mu.Unlock()
	recovered := p.List()
	if len(recovered.Servers) != 2 || len(recovered.Problems) != 0 {
		t.Fatalf("List after recovery = %+v, want 2 servers and no problems", recovered)
	}
}
