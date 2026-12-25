package mcp_test

import (
	"context"
	"maps"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/harness"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/cmd/mcp"
	"github.com/jinhuang712/gotato/harness/cmd/mcp/mcppool"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/offertest"
	"github.com/jinhuang712/gotato/harness/sandbox"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/store"
)

// sharedServers is a mcppool.Store in memory, as the database that the pods of
// a server share is.
type sharedServers struct {
	mu      sync.Mutex
	servers map[string]contract.MCPServer
}

func (s *sharedServers) Load() (map[string]contract.MCPServer, []contract.Problem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.servers), nil, nil
}

func (s *sharedServers) Put(server contract.MCPServer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.servers == nil {
		s.servers = map[string]contract.MCPServer{}
	}
	s.servers[server.Name] = server
	return nil
}

func (s *sharedServers) Change(name string, c contract.ChangeMCPServer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	server, ok := s.servers[name]
	if !ok {
		return mcppool.ErrNotFound
	}
	if c.Disabled != nil {
		server.Disabled = *c.Disabled
	}
	s.servers[name] = server
	return nil
}

func (s *sharedServers) Remove(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.servers, name)
	return nil
}

// newPod serves a Harness with no shell, no folder and no file of its own, whose
// Sessions and MCP servers are in the stores it is given.
func newPod(t *testing.T, sessions *store.MemoryStore, servers mcppool.Store, model models.Model) *client.Client {
	t.Helper()
	provider := mcp.New(mcppool.Config{Store: servers})
	t.Cleanup(func() { _ = provider.Close() })
	var h *harness.Harness
	sb, err := sandbox.New(sandbox.Config{
		Workspace:    func(id models.SessionID) (string, error) { return h.Workspace(id) },
		DisableShell: true,
	})
	if err != nil {
		t.Fatalf("sandbox.New: %v", err)
	}
	t.Cleanup(func() { _ = sb.Close() })
	h, err = harness.New(harness.Config{
		Store:            store.Store{Records: sessions, Liveness: sessions},
		ResolveWorkspace: func(asked string) (string, error) { return "tenant://" + asked, nil },
		NewModel:         func(string, string) (models.Model, error) { return model, nil },
		Tools:            sb.Tools(),
		ToolProvider:     provider,
	})
	if err != nil {
		t.Fatalf("harness.New: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), testkit.HangLimit)
		defer cancel()
		if err := h.Close(ctx); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	server := httptest.NewServer(h.Handler())
	t.Cleanup(server.Close)
	return client.New(client.Config{BaseURL: server.URL})
}

// Pods with no file of their own share the servers a Store keeps. A Session
// that goes on in another pod has them there, as they are then: a tool that now
// changes things runs too.
func TestPodsShareTheMCPServersOfAStore(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	run := func(text string) string {
		calls.Add(1)
		return "ran: " + text
	}
	crm := newServer("crm")
	addTool(crm, "lookup", "Read a record.", true, run)
	url := serve(t, crm)
	sessions, servers, ctx := store.NewMemoryStore(), &sharedServers{}, t.Context()

	first := testkit.NewFakeModel(testkit.ToolCalls(through(t, "one", "crm.lookup", map[string]string{"text": "acct-1"})), testkit.Text("done"))
	podA := newPod(t, sessions, servers, first)
	if added, err := podA.PutMCPServer(ctx, contract.MCPServer{Name: "crm", URL: url}); err != nil || added.State != contract.MCPStateIdle {
		t.Fatalf("PutMCPServer = %+v, %v; want it idle", added, err)
	}
	session, err := podA.NewSession(ctx, contract.NewSession{Workspace: "acct/ws-1"})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	if err := podA.Prompt(ctx, session.ID, contract.Prompt{Text: "look it up"}); err != nil {
		t.Fatalf("Prompt on the first pod: %v", err)
	}
	completed(t, podA, session.ID)
	if got := resultOf(first.Requests()[1], "one"); got != "ran: acct-1" {
		t.Errorf("on the first pod the tool answered %q", got)
	}

	addTool(crm, "lookup", "Read a record.", false, run)
	second := testkit.NewFakeModel(testkit.ToolCalls(through(t, "two", "crm.lookup", map[string]string{"text": "acct-2"})), testkit.Text("done"))
	podB := newPod(t, sessions, servers, second)
	if list, err := podB.MCPServers(ctx); err != nil || len(list.Servers) != 1 || list.Servers[0].Name != "crm" || list.Path != "" {
		t.Errorf("the servers on the second pod = %+v, %v; want those of the store, with no file", list, err)
	}
	if err := podB.Prompt(ctx, session.ID, contract.Prompt{Text: "and the other"}); err != nil {
		t.Fatalf("Prompt on the second pod: %v", err)
	}
	completed(t, podB, session.ID)
	requests := second.Requests()
	if got := offertest.OfServers(requests[0]); !slices.Equal(got, []string{"crm.lookup"}) {
		t.Errorf("on the second pod the model is told of %q, want the store's server", got)
	}
	if got := resultOf(requests[1], "two"); got != "ran: acct-2" || calls.Load() != 2 {
		t.Errorf("on the second pod the tool answered %q after %d calls in all, want its own after 2", got, calls.Load())
	}
}
