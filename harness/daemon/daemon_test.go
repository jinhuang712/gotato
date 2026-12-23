package daemon

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

const (
	// waitFor is how long a test waits for the Daemon.
	waitFor = 10 * time.Second
	// grace is the Grace of a Daemon under test.
	grace = 200 * time.Millisecond
	// pollEvery is how often a test looks at a state it waits for.
	pollEvery = 5 * time.Millisecond
)

// runDir is a directory short enough for a socket path, removed after t.
func runDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "gd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "run")
}

// started is a Daemon serving in a goroutine.
type started struct {
	socket string
	client *http.Client
	done   chan error
}

// start serves a Daemon on a fresh harness and waits for its socket.
func start(ctx context.Context, t *testing.T) started {
	t.Helper()
	h, err := harness.New(harness.Config{NewModel: func(string, string) (models.Model, error) {
		return testkit.NewFakeModel(testkit.Text("done")), nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	return startIn(ctx, t, h, runDir(t))
}

// startIn serves a Daemon of h in dir and waits for its socket.
func startIn(ctx context.Context, t *testing.T, h *harness.Harness, dir string) started {
	t.Helper()
	s := started{socket: contract.SocketPath(dir, os.Getpid()), done: make(chan error, 1)}
	s.client = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", s.socket)
	}}}
	go func() { s.done <- Serve(ctx, Config{Harness: h, RunDir: dir, Grace: grace, Log: io.Discard}) }()
	eventually(t, "the socket", func() bool { _, err := os.Stat(s.socket); return err == nil })
	return s
}

// ended waits for Serve to return and checks that it removed its socket.
func (s started) ended(t *testing.T) {
	t.Helper()
	select {
	case err := <-s.done:
		if err != nil {
			t.Errorf("Serve: %v", err)
		}
	case <-time.After(waitFor):
		t.Fatal("the Daemon did not end")
	}
	if _, err := os.Stat(s.socket); !os.IsNotExist(err) {
		t.Errorf("the socket is still there: %v", err)
	}
}

// eventually fails the test when ok does not hold within waitFor.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitFor)
	tick := time.NewTicker(pollEvery)
	defer tick.Stop()
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		<-tick.C
	}
}

// The Daemon answers on a socket only its user can open, and ends by itself
// once nothing holds it for Grace.
func TestServeAnswersAndEndsWhenIdle(t *testing.T) {
	s := start(context.Background(), t)
	info, err := os.Stat(s.socket)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("socket mode = %o, want 600", mode)
	}
	response, err := s.client.Get("http://daemon" + contract.RouteStatus)
	if err != nil {
		t.Fatalf("status over the socket: %v", err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Errorf("status = %d", response.StatusCode)
	}
	s.ended(t)
}

// A Client on RouteEvents keeps the Daemon alive; when it leaves the Daemon
// ends.
func TestAClientKeepsTheDaemon(t *testing.T) {
	s := start(context.Background(), t)
	ctx, cancel := context.WithCancel(t.Context())
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://daemon"+contract.RouteEvents, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	response, err := s.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-s.done:
		t.Fatalf("the Daemon ended with a Client: %v", err)
	case <-time.After(5 * grace):
	}
	cancel()
	_ = response.Body.Close()
	s.ended(t)
}

// RouteShutdown ends the Daemon, and so does its context.
func TestShutdownAndContextEndTheDaemon(t *testing.T) {
	s := start(context.Background(), t)
	hold, err := s.client.Get("http://daemon" + contract.RouteEvents)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Body.Close() }()
	response, err := s.client.Post("http://daemon"+contract.RouteShutdown, "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Errorf("shutdown = %d, want 202", response.StatusCode)
	}
	s.ended(t)

	ctx, cancel := context.WithCancel(context.Background())
	s = start(ctx, t)
	held, err := s.client.Get("http://daemon" + contract.RouteEvents)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Body.Close() }()
	cancel()
	s.ended(t)
}

// The sweep keeps a live Daemon's socket and removes the stale ones.
func TestSweepRemovesStaleFiles(t *testing.T) {
	s := start(t.Context(), t)
	hold, err := s.client.Get("http://daemon" + contract.RouteEvents)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Body.Close() }()
	dir := filepath.Dir(s.socket)
	gone := contract.SocketPath(dir, 1<<22+7)
	silent := contract.SocketPath(dir, os.Getppid())
	for _, file := range []string{gone, silent} {
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sweep(dir)
	got := contract.Sockets(dir)
	if !slices.Equal(got, []string{s.socket}) {
		t.Errorf("Sockets = %q, want only %q", got, s.socket)
	}
	for _, file := range []string{gone, silent} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Errorf("%s is still there", file)
		}
	}
}

// A Daemon that was killed leaves its socket behind; the next Daemon to
// start in the directory removes it.
func TestAStartingDaemonRemovesTheSocketOfADeadOne(t *testing.T) {
	h, err := harness.New(harness.Config{NewModel: func(string, string) (models.Model, error) {
		return testkit.NewFakeModel(testkit.Text("done")), nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	dir := runDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	left := contract.SocketPath(dir, 1<<22+7)
	if err := os.WriteFile(left, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := startIn(t.Context(), t, h, dir)
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Errorf("the dead Daemon's socket is still there: %v", err)
	}
	if _, err := os.Stat(s.socket); err != nil {
		t.Errorf("the Daemon's own socket: %v", err)
	}
}

// A socket path longer than the system allows is refused with its length,
// not with the system's bare "invalid argument".
func TestATooLongSocketPathSaysSo(t *testing.T) {
	dir := filepath.Join(t.TempDir(), strings.Repeat("d", maxSocketPath))
	listener, _, err := listen(dir)
	if err == nil {
		_ = listener.Close()
		t.Fatal("a socket path too long was listened on")
	}
	socket := contract.SocketPath(dir, os.Getpid())
	if !strings.Contains(err.Error(), "too long") || !strings.Contains(err.Error(), strconv.Itoa(len(socket))) {
		t.Errorf("the error is %q, want it to name the length %d", err, len(socket))
	}
}
