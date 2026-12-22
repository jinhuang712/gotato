package harness

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/mcppool"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// alternatingMCPStore gives the next of its definitions of one server at each
// read, as a file that changes between any two reads does.
type alternatingMCPStore struct {
	mu    sync.Mutex
	defs  []contract.MCPServer
	reads int
}

func (s *alternatingMCPStore) Load() (map[string]contract.MCPServer, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	def := s.defs[s.reads%len(s.defs)]
	s.reads++
	return map[string]contract.MCPServer{def.Name: def}, nil, nil
}

// count is how often the store was read.
func (s *alternatingMCPStore) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads
}

var errReadOnlyStore = errors.New("the test's store takes no change")

func (s *alternatingMCPStore) Put(contract.MCPServer) error                  { return errReadOnlyStore }
func (s *alternatingMCPStore) Change(string, contract.ChangeMCPServer) error { return errReadOnlyStore }
func (s *alternatingMCPStore) Remove(string) error                           { return errReadOnlyStore }

// oneToolServer serves an MCP server with one read-only tool of a name until
// the test ends, and returns its URL.
func oneToolServer(t *testing.T, tool string) string {
	t.Helper()
	server := sdk.NewServer(&sdk.Implementation{Name: tool, Version: "1"}, nil)
	server.AddTool(&sdk.Tool{Name: tool, Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}, InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: tool}}}, nil
		})
	served := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil))
	t.Cleanup(served.Close)
	return served.URL
}

// harnessOnStore is a Harness whose MCP servers are those of store.
func harnessOnStore(t *testing.T, store mcppool.Store) *Harness {
	t.Helper()
	pool := mcppool.New(mcppool.Config{Store: store})
	t.Cleanup(func() { _ = pool.Close() })
	return newRig(t, testkit.NewFakeModel(), func(c *testConfig) { c.MCP = pool }).h
}

// The versions a Run records are those of the servers it pinned, also when the
// configuration changes while the Run is admitted: a version of a definition
// the Run does not use would keep the model from being told of the change.
func TestARunRecordsTheVersionsOfTheServersItPinned(t *testing.T) {
	t.Parallel()
	defs := map[string]contract.MCPServer{}
	versions := map[string]string{}
	for _, tool := range []string{"before", "after"} {
		defs[tool] = contract.MCPServer{Name: "fix", URL: oneToolServer(t, tool)}
		still, release := harnessOnStore(t, &alternatingMCPStore{defs: []contract.MCPServer{defs[tool]}}).pinMCP()
		versions[tool] = still.versions["fix"]
		release()
	}
	if versions["before"] == "" || versions["before"] == versions["after"] {
		t.Fatalf("versions = %v, want one for each definition", versions)
	}
	h := harnessOnStore(t, &alternatingMCPStore{defs: []contract.MCPServer{defs["before"], defs["after"]}})
	for range 4 {
		pinned, release := h.pinMCP()
		tools, err := pinned.sets[0].Tools(t.Context())
		if err != nil || len(tools) != 1 {
			t.Fatalf("the pinned server lists %v, %v; want one tool", tools, err)
		}
		tool := tools[0].Spec().ID
		if got := pinned.versions["fix"]; got != versions[tool] {
			t.Errorf("a Run with the tool %q records the version %q, want %q", tool, got, versions[tool])
		}
		release()
	}
}

// A server is the same before and after its tools are first listed, so a
// Session with a tool turned off is told of no change.
func TestTheFirstListingIsNoChangeOfAServer(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("one"), testkit.Text("two"))
	r, _ := mcpRig(t, map[string]any{"fix": map[string]any{"url": newMCPEcho(t).url, "disabledTools": []string{"echo"}}}, withModel(model))
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	r.completes(s.ID, contract.Prompt{Text: "second"}, 2)
	if request, _ := model.LastRequest(); hasNoticeText(request, postoffice.NoticeMCPChanged, "fix") {
		t.Error("the model was told that a server changed, and nothing did")
	}
}

// A Run admitted with no server stays without one while it goes, though a
// server is added: the next Run is given it.
func TestARunWithNoServerIsGivenNoneAddedLater(t *testing.T) {
	t.Parallel()
	r, global := mcpRig(t, nil, withModel(testkit.NewFakeModel()))
	pinned, release := r.h.pinMCP()
	defer release()
	settled := r.h.setMCPPin("s", pinned, noMCPServers)
	writeMCPServers(t, global, map[string]any{"late": map[string]any{"url": "http://127.0.0.1:1/mcp"}})
	if sets := r.h.liveMCPSets("s"); len(sets) != 0 {
		t.Errorf("the Run in flight was given %d servers, want none", len(sets))
	}
	settled()
	if sets := r.h.liveMCPSets("s"); len(sets) != 1 {
		t.Errorf("after the Run the Session has %d servers, want the one added", len(sets))
	}
}

// A prompt that is refused reads no MCP server's definition and holds none.
func TestARefusedPromptReadsNoMCPServer(t *testing.T) {
	t.Parallel()
	store := &alternatingMCPStore{defs: []contract.MCPServer{{Name: "fix", URL: oneToolServer(t, "fix")}}}
	pool := mcppool.New(mcppool.Config{Store: store})
	t.Cleanup(func() { _ = pool.Close() })
	model, release := blocked(testkit.Text("one"))
	defer release()
	r := newRig(t, model, func(c *testConfig) { c.MCP = pool })
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "first"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	eventually(t, "the model call", func() bool { return len(model.Requests()) == 1 })
	read := store.count()
	for what, p := range map[string]contract.Prompt{"blank": {Text: " "}, "busy": {Text: "second"}} {
		if status, _ := r.prompt(s.ID, p); status == http.StatusAccepted {
			t.Fatalf("the %s prompt was accepted", what)
		}
	}
	if got := store.count(); got != read {
		t.Errorf("refused prompts read the MCP servers %d times, want none", got-read)
	}
}

// Whatever state the file is in, a Run completes, and it has the tools of the
// servers that are right and on, and of no other.
func TestEveryStateOfTheMCPFileCompletesARun(t *testing.T) {
	t.Parallel()
	echo := newMCPEcho(t)
	on, off := `{"url":"`+echo.url+`"}`, `{"url":"`+echo.url+`","disabled":true}`
	for _, tc := range []struct {
		name, file string
		want       []string
	}{
		{name: "absent"},
		{name: "blank", file: " "},
		{name: "no servers", file: `{"mcpServers":{}}`},
		{name: "all disabled", file: `{"mcpServers":{"a":` + off + `,"b":` + off + `}}`},
		{name: "does not parse", file: `{"mcpServers":`},
		{name: "partly right", file: `{"mcpServers":{"a":` + on + `,"b":` + off + `,"c":{"command":1}}}`, want: []string{"a.echo"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			model := testkit.NewFakeModel(testkit.Text("done"))
			r, global := mcpRig(t, nil, withModel(model))
			file := filepath.Join(global, contract.MCPFile)
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			if tc.file != "" {
				if err := os.WriteFile(file, []byte(tc.file), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			s := r.create(t.TempDir())
			r.completes(s.ID, contract.Prompt{Text: "hi"}, 1)
			request, _ := model.LastRequest()
			if got := serverTools(request); !slices.Equal(got, tc.want) {
				t.Errorf("the model was given the tools %q of MCP servers, want %q", got, tc.want)
			}
		})
	}
}

// serverTools names the tools of MCP servers a request holds.
func serverTools(request models.ModelRequest) []string {
	var out []string
	for _, spec := range request.Tools {
		if _, _, ok := contract.MCPToolOf(spec.ID); ok {
			out = append(out, spec.ID)
		}
	}
	return out
}

// A server that failed while a Session's tools were frozen is reached through
// the two fixed tools once it answers, with the Session's tools as they were.
func TestAServerThatFailedAtTheFirstListingIsReachedOnceItAnswers(t *testing.T) {
	t.Parallel()
	echo := newMCPEcho(t)
	var up atomic.Bool
	target, err := url.Parse(echo.url)
	if err != nil {
		t.Fatal(err)
	}
	forward := httputil.NewSingleHostReverseProxy(target)
	proxied := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up.Load() {
			http.Error(w, "starting", http.StatusServiceUnavailable)
			return
		}
		forward.ServeHTTP(w, r)
	}))
	t.Cleanup(proxied.Close)
	model := testkit.NewFakeModel(
		testkit.Text("one"),
		testkit.ToolCalls(mcpCall(t, "find", contract.ToolMCPSearch, contract.MCPSearchArgs{Server: "fix"})),
		testkit.ToolCalls(mcpCall(t, "use", contract.ToolCallTool, contract.CallToolArgs{Tool: "fix.echo", Arguments: map[string]any{"text": "late"}})),
		testkit.Text("two"),
	)
	r, _ := mcpRig(t, map[string]any{"fix": map[string]any{"url": proxied.URL}}, withModel(model))
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	up.Store(true)
	r.completes(s.ID, contract.Prompt{Text: "second"}, 2)

	requests := model.Requests()
	if got := serverTools(requests[0]); len(got) != 0 {
		t.Errorf("a server that failed gave the tools %q", got)
	}
	if got := toolResultText(requests[2], "find"); !strings.Contains(got, "fix.echo") {
		t.Errorf("mcp_search = %q, want the server's tool", got)
	}
	if got := toolResultText(requests[3], "use"); got != "echo: late" {
		t.Errorf("call_tool = %q, want the server's answer", got)
	}
	if !bytes.Equal(marshalTools(t, requests[0].Tools), marshalTools(t, requests[3].Tools)) {
		t.Error("the Session's tools changed when the server answered")
	}
}

// A second server added to a Session that has one is reached through the two
// fixed tools, with the Session's tools as they were.
func TestASecondServerIsReachedWithTheToolsAsTheyWere(t *testing.T) {
	t.Parallel()
	first, second := map[string]any{"url": newMCPEcho(t).url}, map[string]any{"url": newMCPEcho(t).url}
	model := testkit.NewFakeModel(
		testkit.Text("one"),
		testkit.ToolCalls(mcpCall(t, "use", contract.ToolCallTool, contract.CallToolArgs{Tool: "second.echo", Arguments: map[string]any{"text": "added"}})),
		testkit.Text("two"),
	)
	r, global := mcpRig(t, map[string]any{"first": first}, withModel(model))
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	writeMCPServers(t, global, map[string]any{"first": first, "second": second})
	r.completes(s.ID, contract.Prompt{Text: "second"}, 2)

	requests := model.Requests()
	if !hasNoticeText(requests[1], postoffice.NoticeMCPChanged, "second") {
		t.Error("the model was not told of the second server")
	}
	if got := toolResultText(requests[2], "use"); got != "echo: added" {
		t.Errorf("call_tool = %q, want the second server's answer", got)
	}
	if got := serverTools(requests[2]); !slices.Equal(got, []string{"first.echo"}) {
		t.Errorf("the Session's tools of MCP servers are %q, want the first server's alone", got)
	}
}

// The tools a Session froze go with it to a fork, to a point it goes back to
// and to another Daemon, whatever the file names by then. Going back to before
// the first message freezes them anew, since the model has read nothing.
func TestFrozenMCPToolsFollowTheSession(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	model := testkit.NewFakeModel(testkit.Text("1"), testkit.Text("2"), testkit.Text("3"), testkit.Text("4"), testkit.Text("5"))
	r, global := mcpRig(t, map[string]any{"old": map[string]any{"url": newMCPEcho(t).url}}, func(c *testConfig) {
		withModel(model)(c)
		c.DataDir = dir
	})
	s := r.create(t.TempDir())
	expect := func(what string, want ...string) {
		t.Helper()
		request, _ := model.LastRequest()
		if got := serverTools(request); !slices.Equal(got, want) {
			t.Errorf("%s: the tools of MCP servers are %q, want %q", what, got, want)
		}
	}
	r.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	expect("the first Run", "old.echo")
	writeMCPServers(t, global, map[string]any{"new": map[string]any{"url": newMCPEcho(t).url}})
	r.completes(s.ID, contract.Prompt{Text: "second"}, 2)
	r.completes(s.ID, contract.Prompt{Text: "third", Before: r.messageID(s.ID, "second")}, 3)
	expect("back to the second message", "old.echo")
	fork := r.fork(s.ID, "")
	r.completes(fork.ID, contract.Prompt{Text: "fourth"}, 3)
	expect("a fork", "old.echo")

	next, _ := mcpRig(t, map[string]any{"other": map[string]any{"url": newMCPEcho(t).url}}, func(c *testConfig) {
		withModel(model)(c)
		c.DataDir = dir
	})
	next.completes(s.ID, contract.Prompt{Text: "fifth"}, 4)
	expect("another Daemon", "old.echo")
	next.completes(s.ID, contract.Prompt{Text: "anew", Before: next.messageID(s.ID, "first")}, 5)
	expect("back to the first message", "other.echo")
}

// What a Session keeps of MCP servers reads back as its requests hold it: also
// from an earlier version, whose Sessions always had the two fixed tools and
// kept a bare list, or nothing.
func TestStoredMCPToolsReadBack(t *testing.T) {
	t.Parallel()
	const echo = `[{"id":"fix.echo","input_schema":{"type":"object"},"effect":"read"}]`
	const tools = `{"proxies":true,"tools":` + echo + `}`
	for _, tc := range []struct{ name, stored, want string }{
		{"a Run that ended before it listed the tools", mcpNotFrozen, mcpNotFrozen},
		{"a Run and no server", noMCPServers, noMCPServers},
		{"a server that listed nothing", mcpFixedOnly, mcpFixedOnly},
		{"tools", tools, tools},
		{"a Run of an earlier version", "", mcpFixedOnly},
		{"an empty list of an earlier version", `[]`, mcpFixedOnly},
		{"a list of an earlier version", echo, tools},
		{"not JSON", `{`, mcpFixedOnly},
	} {
		info := record.Info{Metadata: map[string]string{contract.SessionMCPTools: tc.stored}, LastRun: &record.RunInfo{}}
		if got := factsOfInfo(info).mcp; got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
	if got := factsOfInfo(record.Info{}).mcp; got != mcpNotFrozen {
		t.Errorf("no Run yet: %s, want %s", got, mcpNotFrozen)
	}
}
