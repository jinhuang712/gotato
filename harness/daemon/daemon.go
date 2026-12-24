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
	// drainTimeout bounds the drain of the Runs in flight.
	drainTimeout = 30 * time.Second
	// shutdownTimeout bounds how long the server waits for the answers under
	// way: the drain ended every stream that is read. It is longer than the 5 s
	// after which the server closes a connection that a Client opened and never
	// used, which is no failure.
	shutdownTimeout = 7 * time.Second
	// closeTimeout bounds what the harness still writes as it closes.
	closeTimeout = 10 * time.Second
	// readHeaderTimeout bounds how long a Client takes to send its headers.
	readHeaderTimeout = 10 * time.Second
	// dialTimeout bounds how long sweep waits for a Daemon to answer.
	dialTimeout = time.Second
	// socketMode keeps the socket to its user.
	socketMode = 0o600
	// bindingSuffix ends the name a socket is bound under before it is private.
	// It is no longer than the ending it stands for, so the name fits where the
	// socket's does.
	bindingSuffix = ".new"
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
	// It goes before this Daemon's own socket appears, so who sees that one
	// finds no dead one.
	sweep(cfg.RunDir)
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
	if err := os.MkdirAll(runDir, contract.RunDirMode); err != nil {
		return nil, "", fmt.Errorf("daemon: create %s: %w", runDir, err)
	}
	socket := contract.SocketPath(runDir, os.Getpid())
	// [FAILURE-CLASS] the system refuses a long path with a bare "invalid argument"; the error names the cause.
	if len(socket) > maxSocketPath {
		return nil, "", fmt.Errorf("daemon: the socket path %s is too long: %d bytes, and the system allows %d", socket, len(socket), maxSocketPath)
	}
	// [SECURITY] only the user who runs the Daemon can talk to it: the socket is restricted under a name no Client looks for before it gets its own.
	hidden := strings.TrimSuffix(socket, filepath.Ext(socket)) + bindingSuffix
	// [LIVENESS] a socket that an earlier process of this pid left under the name would block Listen.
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

// stop drains the harness, shuts the server down and closes the harness. ctx
// has ended, or ends nothing any more.
//
// [DATA-LOSS] each step has a time of its own, so a connection that does not end leaves the harness the time to store the last titles and to remove its Liveness row.
func stop(ctx context.Context, h *harness.Harness, server *http.Server) error {
	ctx = context.WithoutCancel(ctx)
	// A connection that stays would bring the next request here too, where it
	// is refused. A Client that has to connect looks for a Daemon that stays.
	server.SetKeepAlivesEnabled(false)
	return errors.Join(
		within(ctx, drainTimeout, h.Drain),
		shut(ctx, server),
		within(ctx, closeTimeout, h.Close),
	)
}

// shut shuts the server down, and closes the connections that do not end.
func shut(ctx context.Context, server *http.Server) error {
	err := within(ctx, shutdownTimeout, server.Shutdown)
	if err == nil {
		return nil
	}
	// [LIVENESS] a Client that reads nothing cannot keep the Daemon.
	return fmt.Errorf("daemon: shut the server down: %w", errors.Join(err, server.Close()))
}

// within gives step a time of its own.
func within(ctx context.Context, limit time.Duration, step func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	return step(ctx)
}

// sweep removes the sockets in runDir whose process is gone, or that nothing
// listens on. A Daemon that was killed leaves its socket, and nothing else
// removes it: each Client would ask it again as it starts.
func sweep(runDir string) {
	for _, socket := range contract.Sockets(runDir) {
		if !alive(contract.SocketPID(socket)) || defunct(socket) {
			_ = os.Remove(socket)
		}
	}
}

// defunct reports whether it is certain that nothing listens on socket. An
// error that can pass, such as a timeout or too many open files, is no such
// certainty.
func defunct(socket string) bool {
	conn, err := net.DialTimeout("unix", socket, dialTimeout)
	if err == nil {
		_ = conn.Close()
		return false
	}
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ENOTSOCK)
}

// Others lists the sockets in runDir but this process's own. One of them may
// be dead.
func Others(runDir string) []string {
	own := contract.SocketPath(runDir, os.Getpid())
	return slices.DeleteFunc(contract.Sockets(runDir), func(socket string) bool { return socket == own })
}
