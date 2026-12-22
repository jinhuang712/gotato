package harness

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

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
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

// through is a call the model makes with call.
func through(t *testing.T, id models.ToolCallID, tool string, arguments any) models.ToolCall {
	t.Helper()
	return mcpCall(t, id, models.CallToolName, map[string]any{"name": tool, "parameters": arguments})
}

// told are the offers a request tells its model of, by name: the lines of the
// tools_offered notices in it, the later over the earlier.
func told(request models.ModelRequest) map[string]string {
	const kind = postoffice.NoticeToolsOffered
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

// serverTools names the tools of MCP servers a request tells its model of.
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
		if text := models.TextOf(m); m.Role == models.RoleNotice && strings.HasPrefix(text, "<system:"+postoffice.NoticeToolsOffered+">") && strings.Contains(text, part) {
			count++
		}
	}
	return count
}

// mutableMCPTool is a live MCP tool whose spec can be updated between calls to
// simulate server-side effect or schema drift.
type mutableMCPTool struct {
	mu    sync.Mutex
	spec  models.ToolSpec
	calls atomic.Int32
}

func (t *mutableMCPTool) Spec() models.ToolSpec {
	t.mu.Lock()
	defer t.mu.Unlock()
	spec := t.spec
	spec.InputSchema = slices.Clone(spec.InputSchema)
	return spec
}

func (t *mutableMCPTool) setSpec(spec models.ToolSpec) {
	t.mu.Lock()
	t.spec = spec
	t.mu.Unlock()
}

func (t *mutableMCPTool) Execute(_ context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	t.calls.Add(1)
	return okToolResult("ran:" + string(use.Arguments)), nil
}

type mutableMCPSet struct {
	name string
	tool *mutableMCPTool
}

func (s *mutableMCPSet) Spec() models.ToolSetSpec { return models.ToolSetSpec{Name: s.name} }

func (s *mutableMCPSet) Tools(context.Context) ([]models.Tool, error) {
	return []models.Tool{s.tool}, nil
}

// mutableMCPPool implements MCPServers over one mutable ToolSet.
type mutableMCPPool struct {
	set *mutableMCPSet
}

func (p *mutableMCPPool) List() contract.MCPServerList {
	return contract.MCPServerList{Servers: []contract.MCPServerInfo{{Name: p.set.name, Kind: contract.MCPKindHTTP, URL: "http://mutable.invalid"}}}
}

func (p *mutableMCPPool) Check(context.Context, string) (contract.MCPServerInfo, error) {
	return contract.MCPServerInfo{Name: p.set.name, State: contract.MCPStateConnected}, nil
}

func (p *mutableMCPPool) Put(contract.MCPServer) (contract.MCPServerInfo, error) {
	return contract.MCPServerInfo{}, nil
}

func (p *mutableMCPPool) Change(string, contract.ChangeMCPServer) (contract.MCPServerInfo, error) {
	return contract.MCPServerInfo{}, nil
}

func (p *mutableMCPPool) Remove(string) error { return nil }

func (p *mutableMCPPool) Processes(context.Context) map[string]contract.MCPProcess { return nil }

func (p *mutableMCPPool) Pin() ([]models.ToolSet, func()) {
	return []models.ToolSet{p.set}, func() {}
}

type gatedMCPSet struct {
	name    string
	tool    *mutableMCPTool
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (s *gatedMCPSet) Spec() models.ToolSetSpec { return models.ToolSetSpec{Name: s.name} }

func (s *gatedMCPSet) Tools(ctx context.Context) ([]models.Tool, error) {
	s.once.Do(func() { close(s.entered) })
	select {
	case <-s.release:
		return []models.Tool{s.tool}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type gatedMCPPool struct {
	mutableMCPPool
	gated *gatedMCPSet
}

func (p *gatedMCPPool) Pin() ([]models.ToolSet, func()) {
	return []models.ToolSet{p.gated}, func() {}
}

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
