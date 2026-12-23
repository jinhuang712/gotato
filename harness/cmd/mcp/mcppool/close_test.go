package mcppool

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jinhuang712/gotato/internal/testkit"
)

// slowServer is a server that takes its time to end: the end of a session does
// not return until let is called.
type slowServer struct {
	url string
	// asked counts the requests but for the ends of a session, and ending
	// those.
	asked, ending atomic.Int32
	let           func()
}

func newSlowServer(t *testing.T) *slowServer {
	t.Helper()
	held := make(chan struct{})
	s := &slowServer{let: sync.OnceFunc(func() { close(held) })}
	inner := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server {
		return echoServer("slow")
	}, nil)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			s.ending.Add(1)
			<-held
		} else {
			s.asked.Add(1)
		}
		inner.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	t.Cleanup(s.let)
	s.url = server.URL
	return s
}

// entry is a definition of the server; another word is another definition.
func (s *slowServer) entry(word string) map[string]any {
	return map[string]any{"url": s.url, "headers": map[string]string{"X-Word": word}}
}

// soon runs do and fails the test when it waits for the server to end.
func soon(t *testing.T, what string, do func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); do() }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("%s waits for a server to end", what)
	}
}

// A server that takes its time to end holds up neither the admission of a Run,
// nor the list, nor the end of a Run.
func TestNobodyWaitsForAServerToEnd(t *testing.T) {
	slow, dir := newSlowServer(t), t.TempDir()
	writeServers(t, dir, map[string]any{"slow": slow.entry("a")})
	p := newPool(t, dir)
	t.Cleanup(slow.let)
	sets, release := admit(p)
	mustEcho(t, named(t, sets, "slow"), "1")
	writeServers(t, dir, map[string]any{"slow": slow.entry("b")})
	soon(t, "the list", func() { p.List() })
	soon(t, "the end of a Run", release)
	testkit.Eventually(t, "the end of the old server", func() bool { return slow.ending.Load() == 1 })

	sets, release = admit(p)
	slow.let()
	mustEcho(t, named(t, sets, "slow"), "2")
	release()
	held := newSlowServer(t)
	t.Cleanup(held.let)
	writeServers(t, dir, map[string]any{"slow": held.entry("c")})
	sets, release = admit(p)
	mustEcho(t, named(t, sets, "slow"), "3")
	release()
	writeServers(t, dir, map[string]any{})
	soon(t, "the admission of a Run", func() { admit(p) })
	testkit.Eventually(t, "the end of the removed server", func() bool { return held.ending.Load() == 1 })
}

// The server a changed definition names starts once the one it replaces is
// gone: both may want the same port.
func TestAServerStartsOnceTheOneItReplacesIsGone(t *testing.T) {
	slow, dir := newSlowServer(t), t.TempDir()
	writeServers(t, dir, map[string]any{"slow": slow.entry("a")})
	p := newPool(t, dir)
	t.Cleanup(slow.let)
	sets, release := admit(p)
	mustEcho(t, named(t, sets, "slow"), "1")
	release()
	writeServers(t, dir, map[string]any{"slow": slow.entry("b")})
	sets, release = admit(p)
	defer release()
	testkit.Eventually(t, "the end of the old server", func() bool { return slow.ending.Load() == 1 })
	asked := slow.asked.Load()
	answered := make(chan error, 1)
	go func() {
		_, err := echo(named(t, sets, "slow"), "2")
		answered <- err
	}()
	select {
	case err := <-answered:
		t.Fatalf("the new server answered while the old one was ending: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if got := slow.asked.Load(); got != asked {
		t.Fatalf("the new server was sent %d requests while the old one was ending", got-asked)
	}
	slow.let()
	if err := <-answered; err != nil {
		t.Fatal(err)
	}
}

// Close ends the servers at the same time and waits until all are gone.
func TestCloseEndsTheServersTogether(t *testing.T) {
	one, two, dir := newSlowServer(t), newSlowServer(t), t.TempDir()
	writeServers(t, dir, map[string]any{"one": one.entry("a"), "two": two.entry("a")})
	p := New(Config{Dir: dir})
	sets, release := admit(p)
	defer release()
	mustEcho(t, named(t, sets, "one"), "1")
	mustEcho(t, named(t, sets, "two"), "1")
	closed := make(chan error, 1)
	go func() { closed <- p.Close() }()
	testkit.Eventually(t, "both servers to end", func() bool { return one.ending.Load() == 1 && two.ending.Load() == 1 })
	one.let()
	select {
	case err := <-closed:
		t.Fatalf("Close returned before the last server was gone: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	two.let()
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
}
