package mcppool

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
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

func (s *alternatingStore) Load() (map[string]contract.MCPServer, []string, error) {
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
			sets, versions, release := p.Pin()
			if len(sets) != 0 || len(versions) != 0 || len(p.live) != 0 || len(p.open) != 0 {
				t.Errorf("Pin = %d ToolSets, versions %v; the Pool keeps %d live and %d open servers, want none", len(sets), versions, len(p.live), len(p.open))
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
	eventually(t, "the removed server's exit", func() bool { return lines(t, log, "exit") == 1 })
	if len(p.live) != 0 || len(p.open) != 0 {
		t.Errorf("the Pool keeps %d live and %d open servers, want none", len(p.live), len(p.open))
	}
}

// A Run is given the version of the very definition it holds, however the
// servers change while it is admitted.
func TestPinIsOneSnapshotWhileServersChange(t *testing.T) {
	dir := t.TempDir()
	p := newPool(t, dir)
	put := func(command string, disabledTools ...string) {
		if _, err := p.Put(contract.MCPServer{Name: "fix", Command: command, DisabledTools: disabledTools}); err != nil {
			t.Errorf("Put: %v", err)
		}
	}
	put("one")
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
		sets, versions, release := p.Pin()
		if len(sets) != len(versions) {
			t.Errorf("%d ToolSets with the versions %v", len(sets), versions)
		}
		for _, set := range sets {
			held := set.(*toolSet)
			if want := versionOf(held.def, held.disabled); versions[held.def.Name] != want {
				t.Errorf("the version %q of %q, want %q", versions[held.def.Name], held.def.Command, want)
			}
		}
		release()
	}
	changing.Wait()
	if len(p.open) != 0 {
		t.Errorf("the Pool keeps %d open servers after the last left, want none", len(p.open))
	}
}

// A version stays the same from one build to the next: a Session keeps it, and
// another would tell every Session with a server of a change that never was.
// The value of a header or of env is no part of it.
func TestVersionsStayTheSame(t *testing.T) {
	for _, tc := range []struct {
		def  contract.MCPServer
		off  []string
		want string
	}{
		{contract.MCPServer{Name: "web", URL: "http://127.0.0.1:1/mcp", Headers: map[string]string{"Authorization": "one"}}, nil, "a3d0d4c73f8f"},
		{contract.MCPServer{Name: "web", URL: "http://127.0.0.1:1/mcp", Headers: map[string]string{"Authorization": "two"}}, nil, "a3d0d4c73f8f"},
		{contract.MCPServer{Name: "run", Command: "serve", Args: []string{"-v"}, Env: map[string]string{"B": "", "A": ""}}, []string{"y", "x"}, "1194332921b4"},
	} {
		if got := versionOf(tc.def, tc.off); got != tc.want {
			t.Errorf("the version of %s = %s, want %s", tc.def.Name, got, tc.want)
		}
	}
}
