//go:build unix

package client

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// helperVersion is the version testdata/daemon reports.
const helperVersion = "test-version"

// daemonAt serves /healthz and a status with version on socket.
func daemonAt(t *testing.T, socket, version string) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"contract":"2"}`))
	})
	mux.HandleFunc("GET "+contract.RouteStatus, func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(contract.Status{Version: version, Socket: socket})
	})
	serveSocket(t, socket, mux)
}

// staleSocket leaves a socket file that nothing listens on.
func staleSocket(t *testing.T, path string) {
	t.Helper()
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	_ = ln.Close()
}

// age sets a file's times to d before now.
func age(t *testing.T, path string, d time.Duration) {
	t.Helper()
	at := time.Now().Add(-d)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func TestFindSkipsDeadSocketsAndOtherVersions(t *testing.T) {
	dir := shortDir(t)
	dead, older, newer := contract.SocketPath(dir, 1), contract.SocketPath(dir, 2), contract.SocketPath(dir, 3)
	staleSocket(t, dead)
	daemonAt(t, older, "v1")
	daemonAt(t, newer, "v2")
	age(t, older, 2*time.Hour)
	age(t, newer, time.Hour)
	ctx := context.Background()
	cases := []struct {
		version, want string
		ok            bool
	}{{"", newer, true}, {"v1", older, true}, {"v2", newer, true}, {"v9", "", false}}
	for _, tc := range cases {
		got, ok := Find(ctx, dir, tc.version)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("Find(%q) = %q %v, want %q %v", tc.version, got, ok, tc.want, tc.ok)
		}
	}
	if _, ok := Find(ctx, filepath.Join(dir, "none"), ""); ok {
		t.Fatal("Find found a Daemon in a missing directory")
	}
}

// buildHelper builds testdata/daemon and returns the path of the program.
func buildHelper(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "daemon")
	out, err := exec.Command("go", "build", "-o", bin, "./testdata/daemon").CombinedOutput()
	if err != nil {
		t.Fatalf("build the helper: %v\n%s", err, out)
	}
	return bin
}

// stopHelper ends the helper behind socket when the test ends.
func stopHelper(t *testing.T, socket string) int {
	t.Helper()
	pid := contract.SocketPID(socket)
	if pid == 0 {
		t.Fatalf("socket %s names no pid", socket)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGTERM) })
	return pid
}

func TestStartDetachesTheDaemon(t *testing.T) {
	bin := buildHelper(t)
	dir := shortDir(t)
	logFile := filepath.Join(dir, "daemon.log")
	socket, err := Start(context.Background(), bin, filepath.Join(dir, "run"), logFile)
	if err != nil {
		t.Fatal(err)
	}
	pid := stopHelper(t, socket)
	if !New(Config{Socket: socket}).Healthy(context.Background()) {
		t.Fatal("the started Daemon does not answer")
	}
	theirs, err := sessionOf(pid)
	if err != nil {
		t.Fatal(err)
	}
	ours, _ := sessionOf(0)
	if theirs == ours || theirs != pid {
		t.Fatalf("the Daemon's session %d, ours %d, its pid %d: it is not a session of its own", theirs, ours, pid)
	}
	if out, _ := os.ReadFile(logFile); !strings.Contains(string(out), "serving on "+socket) {
		t.Fatalf("log %q does not hold the Daemon's output", out)
	}
}

// On a machine that never ran the Daemon, the directory of its log does not
// exist yet, and Start makes it.
func TestStartMakesTheLogsDirectory(t *testing.T) {
	bin := buildHelper(t)
	dir := shortDir(t)
	logFile := filepath.Join(dir, "logs", "nested", "daemon.log")
	socket, err := Start(context.Background(), bin, filepath.Join(dir, "run"), logFile)
	if err != nil {
		t.Fatalf("Start on a first run: %v", err)
	}
	stopHelper(t, socket)
	if _, err := os.Stat(logFile); err != nil {
		t.Errorf("the log was not created: %v", err)
	}
}

func TestStartFailsWhenTheDaemonExits(t *testing.T) {
	dir := shortDir(t)
	_, err := Start(context.Background(), "/usr/bin/false", dir, filepath.Join(dir, "log"))
	if err == nil || !strings.Contains(err.Error(), "exited") {
		t.Fatalf("got %v, want an error that the Daemon exited", err)
	}
}

func TestConnectFindsOrStarts(t *testing.T) {
	bin := buildHelper(t)
	dir := shortDir(t)
	cfg := ConnectConfig{RunDir: filepath.Join(dir, "run"), Version: func() string { return helperVersion }, Executable: bin, LogFile: filepath.Join(dir, "log")}
	ctx := context.Background()
	c, err := Connect(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	first, err := c.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stopHelper(t, first.Socket)
	c, err = Connect(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := c.Status(ctx); err != nil || again.PID != first.PID {
		t.Fatalf("a second Connect reached %+v (%v), want the running Daemon %d", again, err, first.PID)
	}
	cfg.Version = func() string { return "other" }
	c, err = Connect(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	other, err := c.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stopHelper(t, other.Socket)
	if other.PID == first.PID {
		t.Fatal("Connect reused a Daemon of the wrong version")
	}
}

// probe rejects a Daemon whose Status reports Draining: true so Find/Connect
// never attach new clients to a leaving Daemon.
func TestProbeSkipsDrainingDaemon(t *testing.T) {
	dir := shortDir(t)
	socket := contract.SocketPath(dir, 9999)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"contract":"2"}`))
	})
	mux.HandleFunc("GET "+contract.RouteStatus, func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(contract.Status{Version: "v1", Socket: socket, Draining: true})
	})
	serveSocket(t, socket, mux)
	if probe(context.Background(), socket, "v1") {
		t.Fatal("probe accepted a draining Daemon")
	}
}

// A Client whose program was replaced looks for a Daemon of the new build, and
// starts none beside it.
func TestAClientFindsTheDaemonOfAReplacedProgram(t *testing.T) {
	bin := buildHelper(t)
	dir := shortDir(t)
	runDir := filepath.Join(dir, "run")
	onDisk := helperVersion
	c, err := Connect(t.Context(), ConnectConfig{RunDir: runDir, Version: func() string { return onDisk }, Executable: bin, LogFile: filepath.Join(dir, "log")})
	if err != nil {
		t.Fatal(err)
	}
	first, err := c.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	pid := stopHelper(t, first.Socket)
	onDisk = "the-new-build"
	newer := contract.SocketPath(runDir, 1)
	daemonAt(t, newer, onDisk)
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	testkit.Eventually(t, "the older Daemon to end", func() bool { return syscall.Kill(pid, 0) != nil })
	second, err := c.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if second.Socket != newer {
		stopHelper(t, second.Socket)
		t.Errorf("the Client reaches %+v, want the Daemon of the new build", second)
	}
}

// The Daemon works in the home folder, whichever folder its first Client was in.
func TestStartPutsTheDaemonIntoTheHomeFolder(t *testing.T) {
	bin := buildHelper(t)
	dir, home := shortDir(t), t.TempDir()
	t.Setenv("HOME", home)
	socket, err := Start(t.Context(), bin, filepath.Join(dir, "run"), filepath.Join(dir, "log"))
	if err != nil {
		t.Fatal(err)
	}
	stopHelper(t, socket)
	status, err := New(Config{Socket: socket}).Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !sameFolder(t, status.DataDir, home) {
		t.Errorf("the Daemon works in %s, want %s", status.DataDir, home)
	}
}

func TestConnectLazyRecoversAfterInitialStartFailure(t *testing.T) {
	dir := shortDir(t)
	runDir := filepath.Join(dir, "run")
	c := ConnectLazy(ConnectConfig{
		RunDir:     runDir,
		Version:    func() string { return helperVersion },
		Executable: filepath.Join(dir, "missing-daemon"),
		LogFile:    filepath.Join(dir, "daemon.log"),
	})
	if _, err := c.Status(t.Context()); !errors.Is(err, ErrStart) {
		t.Fatalf("first Status err = %v, want ErrStart", err)
	}

	// Once a Daemon starts answering in runDir, the same Client recovers automatically.
	sock := contract.SocketPath(runDir, 4242)
	daemonAt(t, sock, helperVersion)
	testkit.Eventually(t, "ConnectLazy recovers once Daemon appears", func() bool {
		status, err := c.Status(t.Context())
		return err == nil && status.Version == helperVersion
	})
}

// sameFolder reports whether two paths lead to one folder.
func sameFolder(t *testing.T, a, b string) bool {
	t.Helper()
	one, err := os.Stat(a)
	if err != nil {
		t.Fatal(err)
	}
	other, err := os.Stat(b)
	if err != nil {
		t.Fatal(err)
	}
	return os.SameFile(one, other)
}
