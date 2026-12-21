// Package daemon is the process around a Harness: it serves the Harness on a
// Unix socket, ends once nothing has held it for a while, and drains before
// it goes.
package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jinhuang712/gotato/harness"
	"github.com/jinhuang712/gotato/harness/contract"
)

const (
	// defaultGrace is how long every lease is 0 before the Daemon ends.
	defaultGrace = 30 * time.Second
	// maxIdleCheck is the longest time between two looks at the leases.
	maxIdleCheck = time.Second
	// idleChecksPerGrace is how many looks at the leases fit in one Grace.
	idleChecksPerGrace = 10
	// stopTimeout bounds the drain and the shutdown of the server.
	stopTimeout = 30 * time.Second
	// readHeaderTimeout bounds how long a Client takes to send its headers.
	readHeaderTimeout = 10 * time.Second
	// dialTimeout bounds how long Sockets waits for a Daemon to answer.
	dialTimeout = time.Second
	// runDirMode and socketMode keep the sockets to their user.
	runDirMode = 0o700
	socketMode = 0o600
	// socketPrefix and socketSuffix frame a socket's file name.
	socketPrefix = "daemon-"
	socketSuffix = ".sock"
)

// Config is what Serve runs.
type Config struct {
	// Harness is the service the Daemon serves.
	Harness *harness.Harness
	// RunDir holds the sockets; it is created with mode 0700.
	RunDir string
	// Grace is how long every lease is 0 before the Daemon ends. 0 is 30 s.
	Grace time.Duration
	// Log receives a line when the Daemon starts and ends. Nil discards it.
	Log io.Writer
}

// SocketPath is <runDir>/daemon-<pid>.sock.
func SocketPath(runDir string, pid int) string {
	return filepath.Join(runDir, socketPrefix+strconv.Itoa(pid)+socketSuffix)
}

// Serve listens on the Daemon's socket (mode 0600) and serves until ctx ends,
// RouteShutdown is called, or every lease stayed 0 for Grace. It then drains
// the harness, shuts the server down, closes the harness and removes the
// socket.
func Serve(ctx context.Context, cfg Config) error {
	if cfg.Grace == 0 {
		cfg.Grace = defaultGrace
	}
	if cfg.Log == nil {
		cfg.Log = io.Discard
	}
	// A Daemon that was killed leaves its socket behind, and nothing else
	// removes it: Clients would ask it again at each start. It goes before this
	// Daemon's own socket appears, so who sees that one finds no dead one.
	Sockets(cfg.RunDir)
	listener, socket, err := listen(cfg.RunDir)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(socket) }()
	server := &http.Server{Handler: cfg.Harness.Handler(), ReadHeaderTimeout: readHeaderTimeout}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	fmt.Fprintf(cfg.Log, "daemon: serving on %s\n", socket)
	why, failed := waitForEnd(ctx, cfg, served)
	fmt.Fprintf(cfg.Log, "daemon: ending: %s\n", why)
	return errors.Join(failed, stop(ctx, cfg.Harness, server))
}

// listen opens the Daemon's socket in runDir.
func listen(runDir string) (net.Listener, string, error) {
	if err := os.MkdirAll(runDir, runDirMode); err != nil {
		return nil, "", fmt.Errorf("daemon: create %s: %w", runDir, err)
	}
	socket := SocketPath(runDir, os.Getpid())
	// [FAILURE-CLASS] the system refuses a long path with a bare "invalid argument"; the error names the cause.
	if len(socket) > maxSocketPath {
		return nil, "", fmt.Errorf("daemon: the socket path %s is too long: %d bytes, and the system allows %d", socket, len(socket), maxSocketPath)
	}
	// [LIVENESS] a socket left by an earlier process of this pid would block Listen.
	if err := os.Remove(socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, "", fmt.Errorf("daemon: remove the old socket: %w", err)
	}
	// [SECURITY] only the user who runs the Daemon can talk to it. The socket
	// is bound under a name no Client looks for, restricted, and only then
	// given its name, so it is never there with a wider mode.
	hidden := strings.TrimSuffix(socket, socketSuffix) + bindingSuffix
	_ = os.Remove(hidden)
	listener, err := net.Listen("unix", hidden)
	if err != nil {
		return nil, "", fmt.Errorf("daemon: listen on %s: %w", socket, err)
	}
	if err := errors.Join(os.Chmod(hidden, socketMode), os.Rename(hidden, socket)); err != nil {
		_ = listener.Close()
		_ = os.Remove(hidden)
		return nil, "", fmt.Errorf("daemon: restrict the socket: %w", err)
	}
	return listener, socket, nil
}

// maxSocketPath is the longest path of a Unix socket the system allows.
const maxSocketPath = len(syscall.RawSockaddrUnix{}.Path)

// bindingSuffix ends the name a socket is bound under before it is private.
// It is no longer than socketSuffix, so the name fits where the socket's does.
const bindingSuffix = ".new"

// waitForEnd waits for a reason to end and names it; failed is the server's
// error when it stopped by itself.
func waitForEnd(ctx context.Context, cfg Config, served <-chan error) (why string, failed error) {
	tick := time.NewTicker(min(cfg.Grace/idleChecksPerGrace, maxIdleCheck))
	defer tick.Stop()
	idle := idleClock{grace: cfg.Grace}
	for {
		select {
		case <-ctx.Done():
			return "the context ended", nil
		case <-cfg.Harness.Shutdown():
			return "a Client asked to shut down", nil
		case err := <-served:
			return "the server stopped", fmt.Errorf("daemon: serve: %w", err)
		case now := <-tick.C:
			if idle.over(now, cfg.Harness.Leases()) {
				return "nothing held the Daemon for " + cfg.Grace.String(), nil
			}
		}
	}
}

// idleClock tells when every lease has been 0 for its grace.
type idleClock struct {
	grace time.Duration
	since time.Time
}

// over reports, at a look at the leases, whether they have all been 0 for
// the grace.
func (c *idleClock) over(now time.Time, leases contract.Leases) bool {
	if leases != (contract.Leases{}) {
		c.since = time.Time{}
		return false
	}
	if c.since.IsZero() {
		c.since = now
	}
	return now.Sub(c.since) >= c.grace
}

// stop drains the harness, shuts the server down and closes the harness.
func stop(ctx context.Context, h *harness.Harness, server *http.Server) error {
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopTimeout)
	defer cancel()
	drained := h.Drain(stopCtx)
	shut := server.Shutdown(stopCtx)
	if shut != nil {
		// [LIVENESS] a connection that does not end cannot keep the Daemon.
		shut = errors.Join(shut, server.Close())
	}
	return errors.Join(drained, shut, h.Close(stopCtx))
}

// Sockets lists the sockets in runDir, and removes one whose process is gone
// or whose socket is definitely defunct. Ambiguous dial errors (such as a
// timeout or transient FD exhaustion) preserve the socket file.
func Sockets(runDir string) []string {
	matches, err := filepath.Glob(filepath.Join(runDir, socketPrefix+"*"+socketSuffix))
	if err != nil {
		return nil
	}
	var live []string
	for _, socket := range matches {
		if !alive(pidOf(socket)) {
			_ = os.Remove(socket)
			continue
		}
		switch probeSocket(socket) {
		case socketLive:
			live = append(live, socket)
		case socketDefunct:
			_ = os.Remove(socket)
		}
	}
	return live
}

type socketProbe uint8

const (
	socketLive socketProbe = iota
	socketDefunct
	socketIndeterminate
)

// probeSocket checks whether something listens on socket, distinguishing
// definitely defunct sockets from transient/ambiguous dial errors.
func probeSocket(socket string) socketProbe {
	conn, err := net.DialTimeout("unix", socket, dialTimeout)
	if err == nil {
		_ = conn.Close()
		return socketLive
	}
	if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ENOTSOCK) {
		return socketDefunct
	}
	return socketIndeterminate
}

// Others lists the sockets in runDir but this process's own. One of them may
// be dead.
func Others(runDir string) []string {
	matches, err := filepath.Glob(filepath.Join(runDir, socketPrefix+"*"+socketSuffix))
	if err != nil {
		return nil
	}
	own := SocketPath(runDir, os.Getpid())
	return slices.DeleteFunc(matches, func(socket string) bool { return socket == own })
}

// pidOf reads the process ID from a socket's name, or 0.
func pidOf(socket string) int {
	name := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(socket), socketPrefix), socketSuffix)
	pid, err := strconv.Atoi(name)
	if err != nil {
		return 0
	}
	return pid
}
