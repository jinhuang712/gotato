package client

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"sync"
	"syscall"
	"time"
)

// ErrStart is the error of a request whose Daemon was gone, when no other
// Daemon could be found or started in its place.
var ErrStart = errors.New("client: the Daemon is gone and no other could be started")

// The pauses after a failed redial, before the next one: the first, doubled
// after each failure up to the last.
const (
	redialPauseFirst = 500 * time.Millisecond
	redialPauseMax   = 4 * time.Second
)

// socketDialer dials the socket of the Client's Daemon. When the Daemon is
// gone and redial is set, it finds or starts another and dials that one from
// then on.
type socketDialer struct {
	net    net.Dialer
	redial func(ctx context.Context) (socket string, err error)
	// turn lets one redial run at a time; pause, next and failed are read
	// and written only by its holder.
	turn   chan struct{}
	pause  time.Duration
	next   time.Time
	failed error

	mu     sync.Mutex
	socket string
}

// newSocketDialer returns the dialer of socket, which redial replaces when
// its Daemon is gone. A nil redial keeps socket.
func newSocketDialer(socket string, redial func(context.Context) (string, error)) *socketDialer {
	return &socketDialer{socket: socket, redial: redial, turn: make(chan struct{}, 1)}
}

// current is the socket of the Daemon in use.
func (d *socketDialer) current() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.socket
}

// dial connects to the Daemon in use, or to the one that replaces it.
func (d *socketDialer) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	socket := d.current()
	conn, err := d.net.DialContext(ctx, "unix", socket)
	if err == nil || d.redial == nil || !gone(err) {
		return conn, err
	}
	return d.replace(ctx, socket)
}

// replace finds or starts the Daemon that takes the place of the one at
// dead, unless another dial did so already, and connects to it.
func (d *socketDialer) replace(ctx context.Context, dead string) (net.Conn, error) {
	select {
	case d.turn <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-d.turn }()
	if socket := d.current(); socket != dead {
		return d.net.DialContext(ctx, "unix", socket)
	}
	// [LIVENESS] a Daemon that did not start is tried again after a pause that grows, never in a tight loop.
	if d.failed != nil && time.Now().Before(d.next) {
		return nil, d.failed
	}
	// [OWNERSHIP] a Daemon that answers when asked again keeps its place, so one failed dial starts no second Daemon.
	if conn, err := d.net.DialContext(ctx, "unix", dead); err == nil || !gone(err) {
		return conn, err
	}
	// The new Daemon outlives the request that found the old one gone.
	socket, err := d.redial(context.WithoutCancel(ctx))
	if err != nil {
		d.pause = min(max(d.pause*2, redialPauseFirst), redialPauseMax)
		d.next = time.Now().Add(d.pause)
		d.failed = fmt.Errorf("%w: %w", ErrStart, err)
		return nil, d.failed
	}
	d.pause, d.failed = 0, nil
	d.mu.Lock()
	d.socket = socket
	d.mu.Unlock()
	return d.net.DialContext(ctx, "unix", socket)
}

// gone reports whether a dial error says no Daemon listens on the socket:
// it refuses, or its file is missing. A slow answer is not gone.
func gone(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, fs.ErrNotExist)
}
