package mcppool

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// listener is told of the changes of a Pool as a Client is: it reads the list
// each time, which would hang if it were told under a lock.
type listener struct {
	mu   sync.Mutex
	seen []contract.MCPServerInfo
}

// listen has a listener told of the changes of p, which notes how the server
// name stands each time.
func listen(p *Pool, name string) *listener {
	l := &listener{}
	p.OnChange(func() {
		var now contract.MCPServerInfo
		for _, s := range p.List().Servers {
			if s.Name == name {
				now = s
			}
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		l.seen = append(l.seen, now)
	})
	return l
}

// states are the states the listener saw, one each time it was told.
func (l *listener) states() []contract.MCPState {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]contract.MCPState, len(l.seen))
	for i, s := range l.seen {
		out[i] = s.State
	}
	return out
}

// expect fails the test when the listener was not told of these states alone.
func (l *listener) expect(t *testing.T, what string, want ...contract.MCPState) {
	t.Helper()
	if got := l.states(); !slices.Equal(got, want) {
		t.Errorf("%s: told of the states %q, want %q", what, got, want)
	}
}

// lists lists the tools of set and fails the test when it has no answer.
func lists(t *testing.T, set models.ToolSet) {
	t.Helper()
	if _, err := set.Tools(t.Context()); err != nil {
		t.Fatalf("Tools = %v, want an answer", err)
	}
}

// cannotList lists the tools of set and fails the test when it has an answer.
func cannotList(t *testing.T, set models.ToolSet) {
	t.Helper()
	if _, err := set.Tools(t.Context()); err == nil {
		t.Fatal("Tools answered, want an error")
	}
}

const (
	idle      = contract.MCPStateIdle
	connected = contract.MCPStateConnected
	failed    = contract.MCPStateFailed
)

// The Clients are told once as a server connects and once as it stops while
// idle, each time after the change, and not when it is listed again.
func TestTheClientsAreToldAsAServerConnectsAndStops(t *testing.T) {
	dir := t.TempDir()
	writeServers(t, dir, map[string]any{"fix": map[string]any{"url": echoURL(t, "a")}})
	p := newPool(t, dir)
	p.grace = 20 * time.Millisecond
	l := listen(p, "fix")
	sets, release := admit(p)
	l.expect(t, "an admission")
	lists(t, named(t, sets, "fix"))
	l.expect(t, "the first listing", connected)
	lists(t, named(t, sets, "fix"))
	mustEcho(t, named(t, sets, "fix"), "x")
	l.expect(t, "the same tools again", connected)
	release()
	testkit.Eventually(t, "the idle stop to be told", func() bool { return len(l.states()) > 1 })
	l.expect(t, "the idle stop", connected, idle)
	time.Sleep(4 * p.grace)
	sets, release = admit(p)
	defer release()
	lists(t, named(t, sets, "fix"))
	l.expect(t, "the next Run", connected, idle, connected)
}

// The Clients are told when a connected server lists other tools.
func TestTheClientsAreToldOfOtherTools(t *testing.T) {
	var calls atomic.Int32
	upstream := echoServer("a")
	server := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return upstream }, nil))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	writeServers(t, dir, map[string]any{"fix": map[string]any{"url": server.URL}})
	p := newPool(t, dir)
	l := listen(p, "fix")
	sets, release := admit(p)
	defer release()
	lists(t, named(t, sets, "fix"))
	addDriftEchoTool(upstream, true, "string", &calls) // the same name with another description
	lists(t, named(t, sets, "fix"))
	lists(t, named(t, sets, "fix"))
	l.expect(t, "a tool with another description", connected, connected)
}

// The Clients are told once when a server fails, whether it was idle or
// connected, not when it fails the same way again, and when it is back.
func TestTheClientsAreToldAsAServerFails(t *testing.T) {
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return echoServer("a") }, nil)
	var down atomic.Bool
	down.Store(true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	writeServers(t, dir, map[string]any{"fix": map[string]any{"url": server.URL}})
	p := newPool(t, dir)
	l := listen(p, "fix")
	sets, release := admit(p)
	defer release()
	set := named(t, sets, "fix")
	cannotList(t, set)
	l.expect(t, "an idle server that fails", failed)
	cannotList(t, set)
	l.expect(t, "the same error again", failed)
	down.Store(false)
	lists(t, set)
	l.expect(t, "the server is back", failed, connected)
	down.Store(true)
	cannotList(t, set)
	l.expect(t, "a connected server that fails", failed, connected, failed)
	l.mu.Lock()
	defer l.mu.Unlock()
	if first, last := l.seen[0], l.seen[2]; first.Error == "" || last.Error == "" {
		t.Errorf("the Clients read the errors %q and %q, want why it failed", first.Error, last.Error)
	}
}

// A caller that gives up on a server that does not answer leaves it as it
// stood, and nobody is told; one that waits out the connect timeout finds it
// failed, and the Clients are told once.
func TestACallerThatGivesUpFailsNoServer(t *testing.T) {
	for _, before := range []contract.MCPState{idle, connected} {
		t.Run(string(before), func(t *testing.T) {
			handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return echoServer("a") }, nil)
			var silent atomic.Bool
			asked, stop := make(chan struct{}, 1), make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				r.Body = io.NopCloser(bytes.NewReader(body))
				// The word that a call is canceled gets its answer, and so does the end of a connection.
				if silent.Load() && r.Method == http.MethodPost && !bytes.Contains(body, []byte(`"method":"notifications/`)) {
					select {
					case asked <- struct{}{}:
					default:
					}
					<-stop
				}
				handler.ServeHTTP(w, r)
			}))
			t.Cleanup(server.Close)
			dir := t.TempDir()
			writeServers(t, dir, map[string]any{"fix": map[string]any{"url": server.URL}})
			p := newPool(t, dir)
			t.Cleanup(func() { close(stop) })
			sets, release := admit(p)
			defer release()
			set := named(t, sets, "fix")
			if before == connected {
				lists(t, set)
			}
			silent.Store(true)
			l := listen(p, "fix")

			givesUp := func(what string, ctx context.Context) {
				t.Helper()
				if _, err := set.Tools(ctx); err == nil || ctx.Err() == nil {
					t.Fatalf("%s: Tools = %v, want its own end", what, err)
				}
				l.expect(t, what)
				if got := info(t, p, "fix"); got.State != before || got.Error != "" {
					t.Errorf("%s left the server %s with the error %q, want it %s", what, got.State, got.Error, before)
				}
			}
			canceled, cancel := context.WithCancel(t.Context())
			defer cancel()
			go func() {
				<-asked
				cancel()
			}()
			givesUp("a canceled caller", canceled)
			late, done := context.WithTimeout(t.Context(), 50*time.Millisecond)
			defer done()
			givesUp("a caller out of time", late)

			p.connect = 50 * time.Millisecond
			cannotList(t, set)
			l.expect(t, "the connect timeout", failed)
			if got := info(t, p, "fix"); got.Error == "" {
				t.Error("the server that did not answer in time shows no error")
			}
		})
	}
}

// A server whose ToolSet cannot be made is told of once too.
func TestTheClientsAreToldOfAServerThatCannotBeMade(t *testing.T) {
	p := newPool(t, t.TempDir())
	l := listen(p, "a.b")
	// No definition that passes the checks of the file has such a name.
	set := &toolSet{server: p.newServer(contract.MCPServer{Name: "a.b", Command: "x"})}
	cannotList(t, set)
	cannotList(t, set)
	if got := len(l.states()); got != 1 || set.state != failed {
		t.Errorf("told %d times of a server that is %s, want once and failed", got, set.state)
	}
}

// Nobody is told of a server that is in no list: one that a Run still holds
// after its definition changed, and one of a Pool that closed.
func TestNobodyIsToldOfAServerThatLeft(t *testing.T) {
	url := echoURL(t, "a")
	bad := filepath.Join(t.TempDir(), "no-such-server")
	leave := map[string]func(t *testing.T, p *Pool){
		"retired": func(t *testing.T, p *Pool) {
			t.Helper()
			if err := p.Remove("fix"); err != nil {
				t.Fatal(err)
			}
		},
		"closed": func(_ *testing.T, p *Pool) { _ = p.Close() },
	}
	for _, tc := range []struct {
		name  string
		leave string
		entry map[string]any
		// before says that the server connected before it left, and then is
		// how it lists afterwards.
		before bool
		then   func(*testing.T, models.ToolSet)
	}{
		{"a retired server connects", "retired", map[string]any{"url": url}, false, lists},
		{"a retired server fails", "retired", map[string]any{"command": bad}, false, cannotList},
		{"a connected server is retired", "retired", map[string]any{"url": url}, true, lists},
		{"a server of a closed Pool is asked", "closed", map[string]any{"url": url}, false, cannotList},
		{"a Pool closes with a connected server", "closed", map[string]any{"url": url}, true, cannotList},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeServers(t, dir, map[string]any{"fix": tc.entry})
			p := newPool(t, dir)
			p.grace = 10 * time.Millisecond
			sets, release := admit(p)
			defer release()
			set := named(t, sets, "fix")
			if tc.before {
				lists(t, set)
			}
			l := listen(p, "fix")
			leave[tc.leave](t, p)
			tc.then(t, set)
			release()
			time.Sleep(4 * p.grace)
			l.expect(t, tc.name)
		})
	}
}

// Nobody is told of a listing that ends after its Pool closed.
func TestNobodyIsToldOfAListingThatOutlivesThePool(t *testing.T) {
	asked, answer := make(chan struct{}), make(chan struct{})
	ask := sync.OnceFunc(func() { close(asked) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		ask()
		<-answer
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	writeServers(t, dir, map[string]any{"fix": map[string]any{"url": server.URL}})
	p := newPool(t, dir)
	l := listen(p, "fix")
	sets, release := admit(p)
	defer release()
	set := named(t, sets, "fix")
	var listing sync.WaitGroup
	listing.Go(func() { _, _ = set.Tools(t.Context()) })
	<-asked
	_ = p.Close()
	close(answer)
	listing.Wait()
	l.expect(t, "the listing")
}

// A read of the list tells nobody of the edit it finds, which stays to be told
// until a server that changed tells of both.
func TestReadingTheListTellsNobody(t *testing.T) {
	dir, url := t.TempDir(), echoURL(t, "a")
	p := newPool(t, dir)
	l := listen(p, "fix")
	fix, off := map[string]any{"url": url}, map[string]any{"url": url, "disabled": true}
	for _, servers := range []map[string]any{{"fix": fix}, {"fix": off}, {}, {"fix": fix, "off": off}} {
		writeServers(t, dir, servers)
		p.List()
		p.List()
	}
	l.expect(t, "reading the list")
	if _, err := p.Check(t.Context(), "off"); err != nil {
		t.Fatal(err)
	}
	l.expect(t, "a check of a server that is off")
	if !p.TakeChanged() {
		t.Error("the edits are not kept to be told")
	}
	writeServers(t, dir, map[string]any{"fix": fix})
	if _, err := p.Check(t.Context(), "fix"); err != nil {
		t.Fatal(err)
	}
	l.expect(t, "a check that finds an edit and connects", connected)
	if p.TakeChanged() {
		t.Error("the edit would be told a second time")
	}
}
