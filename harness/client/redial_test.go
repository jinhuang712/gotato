package client

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// healthyAt is serveUntil of a Daemon that answers /healthz.
func healthyAt(t *testing.T, socket string) (stop func()) {
	t.Helper()
	return serveUntil(t, socket, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
}

// serveUntil serves h on socket and returns a function that stops it and
// removes the socket, as a Daemon that ended leaves nothing listening.
func serveUntil(t *testing.T, socket string, h http.Handler) (stop func()) {
	t.Helper()
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(h)
	_ = srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)
	return srv.Close
}

// A Client whose Daemon is gone finds or starts another once, and sends
// every later request there; while its Daemon answers it starts none.
func TestARedialingClientReplacesAGoneDaemon(t *testing.T) {
	dir := shortDir(t)
	first, second := filepath.Join(dir, "a.sock"), filepath.Join(dir, "b.sock")
	stopFirst := healthyAt(t, first)
	var redials atomic.Int32
	c := newSocketClient(newSocketDialer(first, func(context.Context) (string, error) {
		redials.Add(1)
		healthyAt(t, second)
		return second, nil
	}))
	ctx := context.Background()
	for range 2 {
		if !c.Healthy(ctx) {
			t.Fatal("the living Daemon did not answer")
		}
	}
	if n := redials.Load(); n != 0 {
		t.Fatalf("a living Daemon was replaced: %d redials", n)
	}
	stopFirst()
	for range 3 {
		if !c.Healthy(ctx) {
			t.Fatal("the Client did not reach the new Daemon")
		}
	}
	if n := redials.Load(); n != 1 {
		t.Fatalf("the Client redialed %d times, want 1", n)
	}
}

// A redial that fails says ErrStart, and the next request within the pause
// fails the same way without starting another Daemon.
func TestAFailedRedialPausesBeforeTheNext(t *testing.T) {
	dir := shortDir(t)
	var redials atomic.Int32
	c := newSocketClient(newSocketDialer(filepath.Join(dir, "gone.sock"), func(context.Context) (string, error) {
		redials.Add(1)
		return "", errors.New("exited before it answered")
	}))
	ctx := context.Background()
	for range 2 {
		if _, err := c.Status(ctx); !errors.Is(err, ErrStart) {
			t.Fatalf("a request with no Daemon failed with %v, want ErrStart", err)
		}
	}
	if n := redials.Load(); n != 1 {
		t.Fatalf("the Client redialed %d times within the pause, want 1", n)
	}
}

// Nothing came of a request that reached no Daemon, or that the Daemon says did not
// run. After a connection that was cut nobody knows.
func TestARequestThatDidNotRun(t *testing.T) {
	dir := shortDir(t)
	cut := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
	defer cut.Close()
	noDaemon := newSocketClient(newSocketDialer(filepath.Join(dir, "gone.sock"), func(context.Context) (string, error) {
		return "", errors.New("exited before it answered")
	}))
	for name, c := range map[string]struct {
		err  error
		want bool
	}{
		"no socket":      {New(Config{Socket: filepath.Join(dir, "none.sock")}).Prompt(t.Context(), "s", contract.Prompt{}), true},
		"no new Daemon":  {noDaemon.Prompt(t.Context(), "s", contract.Prompt{}), true},
		"cut":            {New(Config{BaseURL: cut.URL}).Prompt(t.Context(), "s", contract.Prompt{}), false},
		"refused":        {&Error{NotRun: true}, true},
		"no word on it":  {&Error{Code: "forward_failed"}, false},
		"nothing failed": {nil, false},
	} {
		if (c.err == nil) != (name == "nothing failed") || NotRun(c.err) != c.want {
			t.Errorf("%s: NotRun(%v) = %v, want %v", name, c.err, NotRun(c.err), c.want)
		}
	}
}

// A request that a Daemon refuses because it ends goes to the Daemon that takes
// its place, with all that it said, and once: a second refusal is the answer.
func TestARefusedRequestGoesToTheNextDaemon(t *testing.T) {
	dir := shortDir(t)
	first, second := filepath.Join(dir, "a.sock"), filepath.Join(dir, "b.sock")
	serveUntil(t, first, endingDaemon())
	took := make(chan contract.Prompt, 2)
	next := http.NewServeMux()
	next.HandleFunc("POST "+contract.RoutePrompt, func(_ http.ResponseWriter, r *http.Request) {
		var p contract.Prompt
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Error(err)
		}
		took <- p
	})
	serveUntil(t, second, next)
	c := newSocketClient(newSocketDialer(first, func(context.Context) (string, error) { return second, nil }))
	if err := c.Prompt(t.Context(), "s1", contract.Prompt{Text: "go on"}); err != nil {
		t.Fatalf("the prompt failed: %v", err)
	}
	if len(took) != 1 || (<-took).Text != "go on" {
		t.Error("the next Daemon did not get the prompt")
	}

	stays := newSocketClient(newSocketDialer(first, func(context.Context) (string, error) { return first, nil }))
	if err := stays.Prompt(t.Context(), "s1", contract.Prompt{}); !IsCode(err, contract.RuntimeCodeDraining) {
		t.Errorf("a Daemon that goes on refusing answered %v", err)
	}
}
