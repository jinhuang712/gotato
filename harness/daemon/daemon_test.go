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
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// grace is the Grace of a Daemon under test.
const grace = 200 * time.Millisecond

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
	testkit.Eventually(t, "the socket", func() bool { _, err := os.Stat(s.socket); return err == nil })
	return s
}

// ended waits for Serve to return and checks that it removed its socket.
func (s started) ended(t *testing.T) {
	t.Helper()
	err := testkit.Receive(t, "the Daemon to end", s.done)
	if err != nil {
		t.Errorf("Serve: %v", err)
	}
	if _, err := os.Stat(s.socket); !os.IsNotExist(err) {
		t.Errorf("the socket is still there: %v", err)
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

// A Client that asked for a stream and reads nothing of it leaves the harness
// the time to close: its Liveness row, for which the next Daemon would wait, is
// gone.
func TestAStuckClientLeavesTheHarnessItsTimeToClose(t *testing.T) {
	// A frame larger than the buffers of a socket waits for its reader.
	model := testkit.NewFakeModel(testkit.Text(strings.Repeat("long ", 200_000)), testkit.Text("a title"))
	data := t.TempDir()
	h, err := harness.New(harness.Config{DataDir: data, NewModel: func(string, string) (models.Model, error) { return model, nil }})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := startIn(ctx, t, h, runDir(t))
	c := client.New(client.Config{Socket: s.socket})
	// Hold a client lease through setup. This test ends Serve by cancellation,
	// even when the Run and stream handshake are farther apart than grace.
	notices, err := c.Notices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = notices.Close() }()
	session, err := c.NewSession(ctx, contract.NewSession{})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Prompt(ctx, session.ID, contract.Prompt{Text: "tell me all of it"}); err != nil {
		t.Fatal(err)
	}
	// Wait for the response headers but leave the oversized frame unread.
	response, err := s.client.Get("http://daemon/v1/sessions/" + session.ID + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("stream = %s", response.Status)
	}
	testkit.Eventually(t, "the Run to end", func() bool { return h.Leases().Runs == 0 })
	rows := func() []string {
		left, err := filepath.Glob(filepath.Join(data, contract.DataSessionsDir, "*", "harness-*.json"))
		if err != nil {
			t.Fatal(err)
		}
		return left
	}
	if len(rows()) != 1 {
		t.Fatalf("the Liveness rows of a Daemon that runs are %q, want its own", rows())
	}
	cancel()
	if err := <-s.done; err == nil || strings.Contains(err.Error(), "harness:") {
		t.Errorf("Serve = %v, want the connection that did not end and nothing of the harness", err)
	}
	if left := rows(); len(left) != 0 {
		t.Errorf("the Daemon left its Liveness row: %q", left)
	}
}

// A Daemon that ends keeps no connection of a Client, whose next request then
// finds another Daemon, or a socket that is gone.
func TestADaemonThatEndsKeepsNoConnection(t *testing.T) {
	release := make(chan struct{})
	model := testkit.ModelFunc(func(ctx context.Context, _ models.ModelRequest) (testkit.Script, error) {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return testkit.Text("done"), nil
	})
	h, err := harness.New(harness.Config{NewModel: func(string, string) (models.Model, error) { return model, nil }})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := startIn(ctx, t, h, runDir(t))
	c := client.New(client.Config{Socket: s.socket})
	session, err := c.NewSession(ctx, contract.NewSession{})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Prompt(ctx, session.ID, contract.Prompt{Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	closes := func() bool {
		response, err := s.client.Get("http://daemon" + contract.RouteStatus)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		return response.Close
	}
	if closes() {
		t.Fatal("a Daemon that runs closes the connection after a request")
	}
	cancel()
	testkit.Eventually(t, "the Daemon to close the connection after a request", closes)
	close(release)
	s.ended(t)
}
