package harness

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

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

// through is a call the model makes with call.
func through(t *testing.T, id models.ToolCallID, tool string, arguments any) models.ToolCall {
	t.Helper()
	return mcpCall(t, id, models.CallToolName, map[string]any{"name": tool, "parameters": arguments})
}

// told are the offers a request tells its model of, by name: the lines of the
// tools_offered notices in it, the later over the earlier.
func told(request models.ModelRequest) map[string]string {
	const kind = postoffice.LetterToolsOffered
	messages := slices.Clone(request.Messages)
	for i, m := range messages {
		text, ok := strings.CutPrefix(models.TextOf(m), "<system:"+kind+">")
		if m.Role != models.RoleNotice || !ok {
			continue
		}
		messages[i] = models.Message{Role: models.RoleNotice, Notice: &models.NoticeInfo{Kind: kind},
			Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: strings.TrimSuffix(text, "</system:"+kind+">")}}}
	}
	return postoffice.ToldOffers(messages)
}

// serverTools names the tools of servers a request tells its model of.
func serverTools(request models.ModelRequest) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(told(request))) {
		if _, _, ok := contract.MCPToolOf(name); ok {
			out = append(out, name)
		}
	}
	return out
}

// offerNotices counts the notices of a request that tell of tools and hold part.
func offerNotices(request models.ModelRequest, part string) int {
	count := 0
	for _, m := range request.Messages {
		if text := models.TextOf(m); m.Role == models.RoleNotice && strings.HasPrefix(text, "<system:"+postoffice.LetterToolsOffered+">") && strings.Contains(text, part) {
			count++
		}
	}
	return count
}

// echoTool answers with the text it is given.
type echoTool struct{}

func (echoTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: "echo", Name: "echo", Description: "Echo the text.", Effect: models.ToolEffectRead,
		InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}}}`)}
}

func (echoTool) Execute(_ context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	var args struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(use.Arguments, &args); err != nil {
		return models.ToolResult{}, err
	}
	return okToolResult("echo: " + args.Text), nil
}

// mutableTool is a tool whose definition can change between two listings, and
// that counts its calls.
type mutableTool struct {
	mu    sync.Mutex
	spec  models.ToolSpec
	calls atomic.Int32
}

// lookupTool is a mutableTool that reads.
func lookupTool() *mutableTool {
	return &mutableTool{spec: models.ToolSpec{ID: "lookup", Name: "lookup", Description: "Read a record.", Effect: models.ToolEffectRead, InputSchema: json.RawMessage(`{"type":"object"}`)}}
}

func (t *mutableTool) Spec() models.ToolSpec {
	t.mu.Lock()
	defer t.mu.Unlock()
	spec := t.spec
	spec.InputSchema = slices.Clone(spec.InputSchema)
	return spec
}

func (t *mutableTool) change(edit func(*models.ToolSpec)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	edit(&t.spec)
}

func (t *mutableTool) Execute(_ context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	t.calls.Add(1)
	return okToolResult("ran:" + string(use.Arguments)), nil
}

// fakeServer is one server of a fakeProvider, under the tools' own IDs.
type fakeServer struct {
	tools       []models.Tool
	off, broken bool
	process     *contract.MCPProcess
	// lists counts how often a Run asked for the tools, which is what starts a
	// server.
	lists atomic.Int32
	// When release is set, a listing closes entered and waits for release.
	entered, release chan struct{}
	enter            sync.Once
}

func newFakeServer(tools ...models.Tool) *fakeServer { return &fakeServer{tools: tools} }

// gated makes the listings of s wait until its release is closed.
func (s *fakeServer) gated() *fakeServer {
	s.entered, s.release = make(chan struct{}), make(chan struct{})
	return s
}

// waitAsked waits until a Run asks s, which is gated, for its tools.
func (s *fakeServer) waitAsked(t *testing.T) {
	t.Helper()
	select {
	case <-s.entered:
	case <-time.After(testkit.HangLimit):
		t.Fatal("no Run asked the server for its tools")
	}
}

// servedTool is a tool as a server had it when it was listed, under the ID a
// ToolProvider gives it.
type servedTool struct {
	models.Tool

	spec models.ToolSpec
}

func (t servedTool) Spec() models.ToolSpec { return t.spec }

// fakeProvider is a ToolProvider of MCP servers in memory, so that no test of the
// package needs an MCP server.
type fakeProvider struct {
	mu      sync.Mutex
	servers map[string]*fakeServer
	changed bool
	reads   int
	pins    []*fakePin
	// measured counts how often the processes of the servers were asked for.
	measured atomic.Int32
}

var (
	_ ToolProvider = (*fakeProvider)(nil)
	_ MCPServers   = (*fakeProvider)(nil)
)

// newFakeProvider checks at the end of the test, once the Harnesses built after
// it are closed, that each pin was released exactly once.
func newFakeProvider(t *testing.T, servers map[string]*fakeServer) *fakeProvider {
	t.Helper()
	p := &fakeProvider{servers: servers}
	t.Cleanup(func() {
		for i, pin := range p.held() {
			if n := pin.released.Load(); n != 1 {
				t.Errorf("the servers of admission %d were released %d times, want once", i+1, n)
			}
		}
	})
	return p
}

// edit puts servers in the place of those there are, as an edit of the
// configuration on disk does.
func (p *fakeProvider) edit(servers map[string]*fakeServer) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.servers, p.changed = servers, true
}

// held are the pins of every admission that found a server on.
func (p *fakeProvider) held() []*fakePin {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.pins)
}

// readCount is how often an admission read the configuration.
func (p *fakeProvider) readCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reads
}

func (p *fakeProvider) Name() string { return contract.ExtensionMCP }

func (p *fakeProvider) Pin() (ToolPin, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reads++
	changed := p.changed
	p.changed = false
	pin := &fakePin{servers: map[string]*fakeServer{}}
	for name, server := range p.servers {
		if !server.off {
			pin.servers[name] = server
		}
	}
	if len(pin.servers) == 0 {
		return nil, changed
	}
	p.pins = append(p.pins, pin)
	return pin, changed
}

func (p *fakeProvider) Servers() []contract.MCPServerInfo {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []contract.MCPServerInfo{}
	for _, name := range slices.Sorted(maps.Keys(p.servers)) {
		out = append(out, contract.MCPServerInfo{Name: name, Kind: contract.MCPKindStdio, Disabled: p.servers[name].off, State: contract.MCPStateIdle})
	}
	return out
}

func (p *fakeProvider) Processes(context.Context) map[string]contract.MCPProcess {
	p.measured.Add(1)
	p.mu.Lock()
	defer p.mu.Unlock()
	out := map[string]contract.MCPProcess{}
	for name, server := range p.servers {
		if server.process != nil {
			out[name] = *server.process
		}
	}
	return out
}

// brokenName is the server whose change fails inside the provider.
const brokenName = "broken"

func (p *fakeProvider) Mount(mux *http.ServeMux, changed func()) {
	mux.HandleFunc("GET "+contract.RouteMCPServers, func(w http.ResponseWriter, _ *http.Request) {
		WriteJSON(w, http.StatusOK, contract.MCPServerList{Servers: p.Servers()})
	})
	mux.HandleFunc("POST "+contract.RouteMCPServers, func(w http.ResponseWriter, r *http.Request) {
		var body contract.MCPServer
		if !DecodeJSON(w, r, &body) {
			return
		}
		if body.Name == brokenName {
			WriteError(w, errors.New("postgres://admin:topsecret@db.internal refused"))
			return
		}
		changed()
		WriteJSON(w, http.StatusOK, contract.MCPServerInfo{Name: body.Name})
	})
}

func (p *fakeProvider) Close() error { return nil }

// fakePin is what one admission of a fakeProvider holds.
type fakePin struct {
	servers  map[string]*fakeServer
	released atomic.Int32
}

func (p *fakePin) Names() []string { return slices.Sorted(maps.Keys(p.servers)) }

func (p *fakePin) List(ctx context.Context, name string) ToolServer {
	server := p.servers[name]
	server.lists.Add(1)
	if server.release != nil {
		server.enter.Do(func() { close(server.entered) })
		select {
		case <-server.release:
		case <-ctx.Done():
			return ToolServer{Name: name}
		}
	}
	out := ToolServer{Name: name}
	if server.broken {
		return out
	}
	for _, tool := range server.tools {
		spec := tool.Spec()
		spec.ID = name + "." + spec.ID
		spec.Name = spec.ID
		out.Tools = append(out.Tools, servedTool{Tool: tool, spec: spec})
	}
	return out
}

func (p *fakePin) Release() { p.released.Add(1) }

// mcpRig gives a Daemon the servers of a fakeProvider.
func mcpRig(t *testing.T, servers map[string]*fakeServer, edit func(*testConfig)) (*rig, *fakeProvider) {
	t.Helper()
	provider := newFakeProvider(t, servers)
	return newRig(t, nil, func(c *testConfig) {
		c.ToolProvider = provider
		edit(c)
	}), provider
}
