package mcppool

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// echoURL serves echoServer over HTTP until the test ends.
func echoURL(t *testing.T, tag string) string {
	t.Helper()
	served := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return echoServer(tag) }, nil))
	t.Cleanup(served.Close)
	return served.URL
}

// alternatingStore gives the next of its definitions at each read, as a
// configuration that changes between any two reads does.
type alternatingStore struct {
	memoryMCPStore

	defs  []contract.MCPServer
	reads int
}

func (s *alternatingStore) Load() (map[string]contract.MCPServer, []contract.Problem, error) {
	def := s.defs[s.reads%len(s.defs)]
	s.reads++
	return map[string]contract.MCPServer{def.Name: def}, nil, nil
}

// Check answers for the server it connected, also when the definition changes
// before it answers.
func TestCheckAnswersForTheServerItConnected(t *testing.T) {
	store := &alternatingStore{defs: []contract.MCPServer{
		{Name: "fix", URL: echoURL(t, "one")}, {Name: "fix", URL: echoURL(t, "two")},
	}}
	p := New(Config{Store: store})
	t.Cleanup(func() { _ = p.Close() })
	for _, want := range store.defs {
		got, err := p.Check(t.Context(), "fix")
		if err != nil || got.URL != want.URL || got.State != contract.MCPStateConnected || len(got.Tools) != 1 {
			t.Errorf("Check = %+v, %v; want %s connected with its tool", got, err, want.URL)
		}
	}
}

// With no server on, a Run is given nothing and the Pool keeps nothing.
func TestNoServerOnKeepsNothing(t *testing.T) {
	off := map[string]any{"command": "x", "disabled": true}
	for name, write := range map[string]func(dir string){
		"absent":         func(string) {},
		"no servers":     func(dir string) { writeServers(t, dir, map[string]any{}) },
		"all disabled":   func(dir string) { writeServers(t, dir, map[string]any{"a": off, "b": off}) },
		"does not parse": func(dir string) { writeText(t, dir, "{") },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write(dir)
			p := newPool(t, dir)
			sets, release := p.Pin()
			if len(sets) != 0 || len(p.live) != 0 || len(p.open) != 0 {
				t.Errorf("Pin = %d ToolSets; the Pool keeps %d live and %d open servers, want none", len(sets), len(p.live), len(p.open))
			}
			release()
		})
	}
}

func writeText(t *testing.T, dir, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, contract.MCPFile), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Once the last server leaves the file and the Runs that held it end, the
// Pool keeps nothing and the server's process is gone.
func TestTheLastServerLeavesNothingBehind(t *testing.T) {
	dir, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	writeServers(t, dir, map[string]any{"fix": stdio("a", log)})
	p := newPool(t, dir)
	held, release := admit(p)
	mustEcho(t, named(t, held, "fix"), "1")
	if err := p.Remove("fix"); err != nil {
		t.Fatal(err)
	}
	mustEcho(t, named(t, held, "fix"), "2")
	release()
	testkit.Eventually(t, "the removed server's exit", func() bool { return lines(t, log, "exit") == 1 })
	if len(p.live) != 0 || len(p.open) != 0 {
		t.Errorf("the Pool keeps %d live and %d open servers, want none", len(p.live), len(p.open))
	}
}

// A Run is given a definition with the tools turned off in that very one,
// however the servers change while it is admitted.
func TestPinIsOneSnapshotWhileServersChange(t *testing.T) {
	dir := t.TempDir()
	p := newPool(t, dir)
	put := func(command string, disabledTools ...string) {
		if _, err := p.Put(contract.MCPServer{Name: "fix", Command: command, DisabledTools: disabledTools}); err != nil {
			t.Errorf("Put: %v", err)
		}
	}
	put("one", "x")
	const rounds = 200
	var changing sync.WaitGroup
	changing.Go(func() {
		for range rounds {
			put("one", "x")
			put("two")
			if err := p.Remove("fix"); err != nil {
				t.Errorf("Remove: %v", err)
			}
		}
	})
	for range rounds {
		sets, release := p.Pin()
		for _, set := range sets {
			held, ok := set.(*toolSet)
			if !ok {
				t.Fatalf("a Run holds a %T, want a *toolSet", set)
			}
			if (held.def.Command == "one") != slices.Equal(held.disabled, []string{"x"}) {
				t.Errorf("a Run holds %q with the tools %q turned off", held.def.Command, held.disabled)
			}
		}
		release()
	}
	changing.Wait()
	if len(p.open) != 0 {
		t.Errorf("the Pool keeps %d open servers after the last left, want none", len(p.open))
	}
}
