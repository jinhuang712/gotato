package client

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// healthyAt serves /healthz on socket and returns a function that stops it
// and removes the socket, as a killed Daemon leaves nothing listening.
func healthyAt(t *testing.T, socket string) (stop func()) {
	t.Helper()
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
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
