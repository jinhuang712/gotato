package client

import (
	"context"
	"fmt"
	"net"
	"sync"
	"time"
)

// The pauses after a failed redial, before the next one: the first, doubled
// after each failure up to the last.
const (
	redialPauseFirst = 500 * time.Millisecond
	redialPauseMax   = 4 * time.Second
)

// place is the socket of a Client's Daemon. ends says that the Daemon told that
// it ends, so the next connection is to be with another.
type place struct {
	socket string
	ends   bool
}

// socketDialer dials the socket of the Client's Daemon. When the Daemon ends or
// is gone and redial is set, it finds or starts another and dials that one from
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

	mu sync.Mutex
	at place
}

// newSocketDialer returns the dialer of socket, which redial replaces when
// its Daemon is gone. A nil redial keeps socket.
func newSocketDialer(socket string, redial func(context.Context) (string, error)) *socketDialer {
	return &socketDialer{at: place{socket: socket}, redial: redial, turn: make(chan struct{}, 1)}
}

// current is where the Daemon in use is.
func (d *socketDialer) current() place {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.at
}

// moveTo makes the Daemon at to the one in use.
func (d *socketDialer) moveTo(to place) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.at = to
}

// moves reports whether another Daemon takes the place of one that ends. A Client
// of one address, which has no dialer, stays with it.
func (d *socketDialer) moves() bool { return d != nil && d.redial != nil }

// leave has the next connection go to another Daemon than the one in use, which
// said that it ends. When it was another one that ends, as one behind it, the
// search finds the one in use again.
func (d *socketDialer) leave() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.at.ends = d.moves()
}

// dial connects to the Daemon in use, or to the one that replaces it.
func (d *socketDialer) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	at := d.current()
	if at.ends {
		return d.replace(ctx, at)
	}
	conn, err := d.connect(ctx, at.socket)
	switch {
	case LossOf(err) != LossDaemon:
		return conn, err
	case d.redial == nil:
		// [LIVENESS] no other Daemon takes the socket of one that is gone, so nobody is to wait for it.
		return nil, fmt.Errorf("%w: %w", ErrStart, err)
	}
	return d.replace(ctx, at)
}

// connect dials one socket.
func (d *socketDialer) connect(ctx context.Context, socket string) (net.Conn, error) {
	return d.net.DialContext(ctx, "unix", socket)
}

// replace finds or starts the Daemon that takes the place of the one at
// before, unless another dial did so already, and connects to it.
func (d *socketDialer) replace(ctx context.Context, before place) (net.Conn, error) {
	select {
	case d.turn <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-d.turn }()
	if now := d.current(); now != before {
		return d.connect(ctx, now.socket)
	}
	// [LIVENESS] a Daemon that did not start is tried again after a pause that grows, never in a tight loop.
	if d.failed != nil && time.Now().Before(d.next) {
		return nil, d.failed
	}
	if !before.ends {
		// [OWNERSHIP] a Daemon that answers when asked again keeps its place, so one failed dial starts no second Daemon.
		if conn, err := d.connect(ctx, before.socket); LossOf(err) != LossDaemon {
			return conn, err
		}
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
	d.moveTo(place{socket: socket})
	return d.connect(ctx, socket)
}
