package client

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"time"
)

// EnvRunDir is the environment variable through which Start tells the Daemon
// the directory to put its socket in.
const EnvRunDir = "GOTATO_RUN_DIR"

// The waits of Find and Start.
const (
	// probeTimeout bounds how long one socket may take to answer.
	probeTimeout = time.Second
	// startTimeout bounds how long Start waits for a new Daemon to answer.
	startTimeout = 10 * time.Second
	// startPoll is how often Start asks a new Daemon whether it answers.
	startPoll = 50 * time.Millisecond
)

// The modes of what Start creates: the person's own.
const (
	logFileMode = 0o600
	runDirMode  = 0o700
)

// SocketPath returns the path of the socket of the Daemon with pid in runDir.
func SocketPath(runDir string, pid int) string {
	return filepath.Join(runDir, "daemon-"+strconv.Itoa(pid)+".sock")
}

// Find returns the socket of a Daemon in runDir that answers Healthy and
// reports the wanted version (any version when version is empty). It tries
// daemon-*.sock files, newest first.
func Find(ctx context.Context, runDir, version string) (socket string, ok bool) {
	for _, path := range socketsNewestFirst(runDir) {
		if probe(ctx, path, version) {
			return path, true
		}
	}
	return "", false
}

// socketsNewestFirst lists the daemon-*.sock files of runDir, newest first.
func socketsNewestFirst(runDir string) []string {
	paths, _ := filepath.Glob(filepath.Join(runDir, "daemon-*.sock"))
	type found struct {
		path string
		mod  time.Time
	}
	var all []found
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		all = append(all, found{path: path, mod: info.ModTime()})
	}
	slices.SortStableFunc(all, func(a, b found) int { return b.mod.Compare(a.mod) })
	out := make([]string, len(all))
	for i, f := range all {
		out[i] = f.path
	}
	return out
}

// probe reports whether the socket answers Healthy, is not draining, and has
// the requested version.
func probe(ctx context.Context, socket, version string) bool {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	c := New(Config{Socket: socket})
	defer c.http.CloseIdleConnections()
	if !c.Healthy(ctx) {
		return false
	}
	status, err := c.Status(ctx)
	if err != nil {
		return version == ""
	}
	if status.Draining {
		return false
	}
	return version == "" || status.Version == version
}

// Start runs `<executable> daemon` as a process of its own session, detached
// from this process's terminal and lifetime, with its output appended to
// logFile, and waits up to 10 s for its socket to answer Healthy.
func Start(ctx context.Context, executable, runDir, logFile string) (socket string, err error) {
	if err := os.MkdirAll(runDir, runDirMode); err != nil {
		return "", fmt.Errorf("client: create the run directory %s: %w", runDir, err)
	}
	if err := os.MkdirAll(filepath.Dir(logFile), runDirMode); err != nil {
		return "", fmt.Errorf("client: create the directory of the Daemon's log %s: %w", logFile, err)
	}
	log, err := os.OpenFile(logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, logFileMode)
	if err != nil {
		return "", fmt.Errorf("client: open the Daemon's log %s: %w", logFile, err)
	}
	defer func() { _ = log.Close() }()
	cmd := exec.Command(executable, "daemon")
	cmd.Stdout, cmd.Stderr = log, log
	cmd.Env = append(os.Environ(), EnvRunDir+"="+runDir)
	cmd.SysProcAttr = detached()
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("client: start the Daemon %s: %w", executable, err)
	}
	exited := make(chan error, 1)
	// [LIVENESS] the Daemon is reaped when it ends, so it leaves no zombie.
	go func() { exited <- cmd.Wait() }()
	socket = SocketPath(runDir, cmd.Process.Pid)
	if err := awaitHealthy(ctx, socket, exited); err != nil {
		return "", fmt.Errorf("client: the Daemon %s (pid %d): %w", executable, cmd.Process.Pid, err)
	}
	return socket, nil
}

// awaitHealthy polls the socket until it answers Healthy, the process ends,
// ctx ends or startTimeout passes.
func awaitHealthy(ctx context.Context, socket string, exited <-chan error) error {
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	ticker := time.NewTicker(startPoll)
	defer ticker.Stop()
	for {
		if probe(ctx, socket, "") {
			return nil
		}
		select {
		case err := <-exited:
			if err == nil {
				err = errors.New("exit status 0")
			}
			return fmt.Errorf("exited before it answered, see its log: %w", err)
		case <-ctx.Done():
			return fmt.Errorf("did not answer on %s: %w", socket, ctx.Err())
		case <-ticker.C:
		}
	}
}

// ConnectConfig says where to find a Daemon and how to start one.
type ConnectConfig struct {
	// RunDir holds the Daemons' sockets.
	RunDir string
	// Version is the version a Daemon must report; empty takes any.
	Version string
	// Executable is the program to run as `<Executable> daemon`; empty is
	// this process's own executable.
	Executable string
	// LogFile receives a started Daemon's output.
	LogFile string
	// Redial makes the Client find or start a Daemon again, as Connect does,
	// when its Daemon is gone: its socket refuses or is missing. A request
	// that finds no Daemon and starts none fails with ErrStart, and the next
	// attempt waits a pause that grows from 0.5 s to 4 s.
	Redial bool
}

// Connect finds a Daemon or starts one, and returns its Client.
func Connect(ctx context.Context, cfg ConnectConfig) (*Client, error) {
	socket, err := findOrStart(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if !cfg.Redial {
		return New(Config{Socket: socket}), nil
	}
	redial := func(ctx context.Context) (string, error) { return findOrStart(ctx, cfg) }
	return newSocketClient(newSocketDialer(socket, redial)), nil
}

// findOrStart returns the socket of a Daemon it finds, or of one it starts.
func findOrStart(ctx context.Context, cfg ConnectConfig) (string, error) {
	if socket, ok := Find(ctx, cfg.RunDir, cfg.Version); ok {
		return socket, nil
	}
	executable := cfg.Executable
	if executable == "" {
		self, err := os.Executable()
		if err != nil {
			return "", fmt.Errorf("client: find this program to start the Daemon: %w", err)
		}
		executable = self
	}
	return Start(ctx, executable, cfg.RunDir, cfg.LogFile)
}
