package client

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The waits of Find and Start.
const (
	// probeTimeout bounds how long one socket may take to answer.
	probeTimeout = time.Second
	// startTimeout bounds how long Start waits for a new Daemon to answer.
	startTimeout = 10 * time.Second
	// startPoll is how often Start asks a new Daemon whether it answers.
	startPoll = 50 * time.Millisecond
)

// logFileMode keeps the Daemon's log to its user.
const logFileMode = 0o600

// Find returns the socket of a Daemon in runDir that answers Healthy and
// reports the wanted version (any version when version is empty). It tries
// the newest first.
func Find(ctx context.Context, runDir, version string) (socket string, ok bool) {
	for _, path := range contract.Sockets(runDir) {
		if probe(ctx, path, version) {
			return path, true
		}
	}
	return "", false
}

// probe reports whether the Daemon of the socket answers Healthy, is not
// draining, and has the requested version. One whose status cannot be read
// counts only when any version will do: a Daemon that has just started answers
// Healthy first, and one that drains refuses the next Run itself.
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

type startSpec struct {
	executable, runDir, logFile, version string
}

// Start runs `<executable> daemon` as a process of its own session, detached
// from this process's terminal and lifetime, with its output appended to
// logFile, and waits up to 10 s for its socket to answer Healthy. The Daemon
// works in the person's home folder: it serves every Client, so the folder of
// the one that happened to start it must not decide where its servers work, nor
// be kept in use.
func Start(ctx context.Context, executable, runDir, logFile string) (socket string, err error) {
	return startWithLock(ctx, nil, startSpec{executable: executable, runDir: runDir, logFile: logFile})
}

func startWithLock(ctx context.Context, lock *startLock, spec startSpec) (socket string, err error) {
	cmd, exited, done, err := launchDaemonProcess(spec.executable, spec.runDir, spec.logFile)
	if err != nil {
		return "", err
	}
	lock.record(cmd.Process.Pid, spec.version)
	socket = contract.SocketPath(spec.runDir, cmd.Process.Pid)
	if processExited, err := awaitHealthy(ctx, socket, exited); err != nil {
		if processExited {
			lock.clear()
		} else if ctx.Err() == nil && !probe(context.Background(), socket, "") {
			// [LIVENESS] only kill a Daemon that timed out without answering; never kill one on caller cancellation because another client may have already adopted it.
			stopUnreadyDaemon(cmd, done)
			lock.clear()
		}
		return "", fmt.Errorf("client: the Daemon %s (pid %d): %w", spec.executable, cmd.Process.Pid, err)
	}
	lock.clear()
	return socket, nil
}

func launchDaemonProcess(executable, runDir, logFile string) (*exec.Cmd, <-chan error, <-chan struct{}, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("client: find the folder the Daemon works in: %w", err)
	}
	if err := os.MkdirAll(runDir, contract.RunDirMode); err != nil {
		return nil, nil, nil, fmt.Errorf("client: create the run directory %s: %w", runDir, err)
	}
	if err := os.MkdirAll(filepath.Dir(logFile), contract.RunDirMode); err != nil {
		return nil, nil, nil, fmt.Errorf("client: create the directory of the Daemon's log %s: %w", logFile, err)
	}
	log, err := os.OpenFile(logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, logFileMode)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("client: open the Daemon's log %s: %w", logFile, err)
	}
	defer func() { _ = log.Close() }()
	cmd := exec.Command(executable, "daemon")
	cmd.Dir = home
	cmd.Stdout, cmd.Stderr = log, log
	// Environ names the folder too, as PWD.
	cmd.Env = append(cmd.Environ(), contract.EnvRunDir+"="+runDir)
	cmd.SysProcAttr = detached()
	if err := cmd.Start(); err != nil {
		return nil, nil, nil, fmt.Errorf("client: start the Daemon %s: %w", executable, err)
	}
	exited := make(chan error, 1)
	done := make(chan struct{})
	// [LIVENESS] the Daemon is reaped when it ends, so it leaves no zombie.
	go func() {
		exited <- cmd.Wait()
		close(done)
	}()
	return cmd, exited, done, nil
}

// stopUnreadyDaemon terminates a Daemon child that never became healthy before
// returning so releasing the start lock cannot leave a duplicate racing the next caller.
// [LIVENESS] kill an unready Daemon before releasing the start lock so a second caller cannot spawn a duplicate beside it.
func stopUnreadyDaemon(cmd *exec.Cmd, done <-chan struct{}) {
	if cmd.Process == nil {
		return
	}
	if err := cmd.Process.Kill(); err != nil {
		return
	}
	select {
	case <-done:
	case <-time.After(probeTimeout):
	}
}

// awaitHealthy polls the socket until it answers Healthy, the process ends,
// ctx ends or startTimeout passes.
func awaitHealthy(ctx context.Context, socket string, exited <-chan error) (processExited bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	ticker := time.NewTicker(startPoll)
	defer ticker.Stop()
	for {
		if probe(ctx, socket, "") {
			return false, nil
		}
		select {
		case err := <-exited:
			if err == nil {
				err = errors.New("exit status 0")
			}
			return true, fmt.Errorf("exited before it answered, see its log: %w", err)
		case <-ctx.Done():
			return false, fmt.Errorf("did not answer on %s: %w", socket, ctx.Err())
		case <-ticker.C:
		}
	}
}

// ConnectConfig says where to find a Daemon and how to start one.
type ConnectConfig struct {
	// RunDir holds the Daemons' sockets.
	RunDir string
	// Version says which version a Daemon must report. It is asked before each
	// search, since the program may be replaced while the Client runs. Nil
	// takes any.
	Version func() string
	// Executable is the program to run as `<Executable> daemon`; empty is
	// this process's own executable.
	Executable string
	// LogFile receives a started Daemon's output.
	LogFile string
}

// Connect finds a Daemon or starts one, and returns its Client. The Client does
// so again when its Daemon ends or is gone: it says so, or its socket refuses
// or is missing. A request that finds no Daemon and starts none fails with
// ErrStart, and the next attempt waits a pause that grows from 0.5 s to 4 s.
func Connect(ctx context.Context, cfg ConnectConfig) (*Client, error) {
	socket, err := findOrStart(ctx, cfg)
	if err != nil {
		return nil, err
	}
	redial := func(ctx context.Context) (string, error) { return findOrStart(ctx, cfg) }
	return newSocketClient(newSocketDialer(socket, redial)), nil
}

// ConnectLazy returns a Client that finds or starts a Daemon on its first
// request and reconnects automatically on later calls. Unlike Connect, an
// initial startup failure does not permanently disable the Client: callers get
// ErrStart with the same bounded backoff (0.5 s to 4 s) until a Daemon answers.
func ConnectLazy(cfg ConnectConfig) *Client {
	redial := func(ctx context.Context) (string, error) { return findOrStart(ctx, cfg) }
	dialer := newSocketDialer("", redial)
	dialer.at.ends = true
	return newSocketClient(dialer)
}

// findOrStart returns the socket of a Daemon it finds, or of one it starts.
func findOrStart(ctx context.Context, cfg ConnectConfig) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if socket, ok := Find(ctx, cfg.RunDir, configuredVersion(cfg)); ok {
		return socket, nil
	}
	lock, err := acquireStartLock(ctx, cfg.RunDir)
	if err != nil {
		return "", err
	}
	defer lock.release()
	// [CONCURRENCY] recheck under the cross-process lock so simultaneous cold starts spawn one Daemon.
	version := configuredVersion(cfg)
	if socket, ok := Find(ctx, cfg.RunDir, version); ok {
		return socket, nil
	}
	if socket, ok, err := awaitRecordedStart(ctx, lock, cfg.RunDir, version); err != nil {
		return "", err
	} else if ok {
		return socket, nil
	}
	executable, err := resolveExecutable(cfg.Executable)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return startWithLock(ctx, lock, startSpec{executable: executable, runDir: cfg.RunDir, logFile: cfg.LogFile, version: version})
}

func configuredVersion(cfg ConnectConfig) string {
	if cfg.Version == nil {
		return ""
	}
	return cfg.Version()
}

func resolveExecutable(executable string) (string, error) {
	if executable != "" {
		return executable, nil
	}
	self, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("client: find this program to start the Daemon: %w", err)
	}
	return self, nil
}

type pendingDaemon struct {
	pid             int
	socket, version string
	remaining       time.Duration
}

// awaitRecordedStart waits for an already-launched Daemon recorded in
// start.lock by an earlier process that exited before readiness, preventing
// duplicate Daemons across independent CLI invocations.
func awaitRecordedStart(ctx context.Context, lock *startLock, runDir, version string) (socket string, ok bool, err error) {
	pid, remaining, hasPending := lock.pending(version)
	if !hasPending {
		return "", false, nil
	}
	pending := pendingDaemon{pid: pid, socket: contract.SocketPath(runDir, pid), version: version, remaining: remaining}
	if ready, gone := checkRecorded(ctx, lock, pending); ready || gone {
		return pending.socket, ready, nil
	}
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if pending.remaining <= 0 {
		// [LIVENESS] a recorded Daemon PID is still alive past startTimeout: return a bounded error instead of spawning a duplicate beside it.
		return "", false, fmt.Errorf("client: Daemon (pid %d) is still starting on %s", pending.pid, pending.socket)
	}
	return pollRecordedStart(ctx, lock, pending)
}

func checkRecorded(ctx context.Context, lock *startLock, p pendingDaemon) (ready, gone bool) {
	if probe(ctx, p.socket, p.version) {
		lock.clear()
		return true, false
	}
	if !processAlive(p.pid) {
		lock.clear()
		return false, true
	}
	return false, false
}

func pollRecordedStart(ctx context.Context, lock *startLock, p pendingDaemon) (string, bool, error) {
	waitCtx, cancel := context.WithTimeout(ctx, p.remaining)
	defer cancel()
	ticker := time.NewTicker(startPoll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return "", false, ctx.Err()
		case <-waitCtx.Done():
			return finishRecordedWait(ctx, lock, p)
		case <-ticker.C:
			if ready, gone := checkRecorded(waitCtx, lock, p); ready || gone {
				return p.socket, ready, nil
			}
		}
	}
}

func finishRecordedWait(ctx context.Context, lock *startLock, p pendingDaemon) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if ready, gone := checkRecorded(ctx, lock, p); ready || gone {
		return p.socket, ready, nil
	}
	return "", false, fmt.Errorf("client: Daemon (pid %d) is still starting on %s", p.pid, p.socket)
}
