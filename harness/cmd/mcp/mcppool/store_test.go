package mcppool

import (
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type memoryMCPStore struct {
	mu      sync.Mutex
	servers map[string]contract.MCPServer
	loadErr error
}

func (s *memoryMCPStore) Load() (map[string]contract.MCPServer, []contract.Problem, error) {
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

func (s *aliasingMCPStore) Load() (map[string]contract.MCPServer, []contract.Problem, error) {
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
	if len(list.Servers) != 1 || len(list.Problems) != 1 || list.Problems[0] != (contract.Problem{Why: "mcp store is unavailable"}) {
		t.Fatalf("List during outage = %+v, want 1 kept server and sanitized problem", list)
	}
	if strings.Contains(list.Problems[0].Why, "topsecret") || strings.Contains(list.Problems[0].Why, "db.internal") {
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

// A Pool over a Store never speaks of the person's file, which it has none of.
func TestAPoolOverAStoreNamesNoFile(t *testing.T) {
	p := New(Config{Store: &memoryMCPStore{servers: map[string]contract.MCPServer{"both": {Command: "x", URL: "http://h"}}}})
	t.Cleanup(func() { _ = p.Close() })
	_, err := p.Check(t.Context(), "nope")
	if !errors.Is(err, ErrNotFound) || strings.Contains(err.Error(), contract.MCPFile) {
		t.Errorf("Check = %v, want no such server and no file", err)
	}
	if list := p.List(); len(list.Problems) != 1 || strings.Contains(list.Problems[0].String(), contract.MCPFile) || !strings.Contains(list.Problems[0].Why, `"both"`) {
		t.Errorf("problems = %q, want one that names the server and no file", list.Problems)
	}
}
