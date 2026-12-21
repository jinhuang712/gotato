package client

import (
	"context"
	"errors"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// The waits between attempts to reconnect a Watch: the first, doubled after
// each failed attempt up to the last.
const (
	watchBackoffFirst = 200 * time.Millisecond
	watchBackoffMax   = 5 * time.Second
)

// codeCannotResume is the code of a stream that cannot go on from a Position,
// because the Record was replaced.
const codeCannotResume = "cannot_resume"

// ConnState is the state of a Watch's connection.
type ConnState string

// The states a Watch reports.
const (
	// ConnStateConnected says the stream is open.
	ConnStateConnected ConnState = "connected"
	// ConnStateReconnecting says the stream dropped or an attempt failed, and
	// the Watch tries again after a wait.
	ConnStateReconnecting ConnState = "reconnecting"
	// ConnStateLost says the Watch gave up, with the error it returns.
	ConnStateLost ConnState = "lost"
)

// Watcher receives what a Watch sees. A nil func is skipped.
type Watcher struct {
	// Apply is called for every Event in order.
	Apply func(core.Event)
	// CaughtUp is called after each connection, once Apply has had every Event
	// the Record held when the stream opened, so a Client can show a long
	// history at once rather than as it arrives.
	CaughtUp func()
	// Reset is called when the Record was replaced; Events from its start
	// follow.
	Reset func()
	// State is called on each change of the connection.
	State func(ConnState, error)
}

// watch is the state of one Watch.
type watch struct {
	client    *Client
	session   string
	w         Watcher
	pos       Position
	connected bool
	resets    int
	backoff   time.Duration
	// moved is when the stream last moved to another Daemon.
	moved time.Time
	// behind says CaughtUp is due once the position reaches head.
	behind bool
	head   uint64
}

// Watch follows a Session until ctx ends. It calls Apply for every Event in
// order, from the start of the Record. When the connection drops it
// reconnects with a backoff (200 ms doubling to 5 s) and resumes after the
// last stored Event it delivered, so no stored Event is delivered twice or
// skipped. A stream that moved to another Daemon of the desk goes on there at
// once, and State hears of no lost connection. When the Daemon answers
// cannot_resume, or not_found after a first success, it calls Reset and starts
// again from 0. It returns ctx's error, or the error of a first attempt that
// found no Session.
func (c *Client) Watch(ctx context.Context, session string, w Watcher) error {
	wt := &watch{client: c, session: session, w: w, backoff: watchBackoffFirst}
	for {
		err := wt.attempt(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := wt.after(ctx, err); err != nil {
			return err
		}
	}
}

// after acts on the error an attempt ended with. It returns nil once the next
// attempt is due, and the error the Watch ends with when there is none.
func (wt *watch) after(ctx context.Context, err error) error {
	switch {
	case IsCode(err, codeCannotResume), IsCode(err, string(models.CodeNotFound)) && wt.connected:
		wt.reset()
		wt.resets++
		if wt.resets == 1 {
			return nil
		}
		wt.state(ConnStateReconnecting, err)
		return wt.wait(ctx)
	case IsCode(err, string(models.CodeNotFound)):
		wt.state(ConnStateLost, err)
		return err
	case errors.Is(err, errFrameTooLarge):
		wt.state(ConnStateLost, err)
		return err
	case errors.Is(err, errMoved):
		return wt.move(ctx)
	}
	wt.state(ConnStateReconnecting, err)
	return wt.wait(ctx)
}

// move lets a stream that moved go on at once.
func (wt *watch) move(ctx context.Context) error {
	again := time.Since(wt.moved) < watchBackoffFirst
	wt.moved = time.Now()
	if again {
		// [LIVENESS] a stream that moves again at once waits first, never in a tight loop.
		return wt.wait(ctx)
	}
	return nil
}

// attempt opens the stream once and applies its Events until it ends.
func (wt *watch) attempt(ctx context.Context) error {
	stream, err := wt.client.Stream(ctx, wt.session, wt.pos)
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	wt.connected = true
	wt.resets = 0
	wt.backoff = watchBackoffFirst
	wt.pos.Epoch = stream.Epoch()
	wt.state(ConnStateConnected, nil)
	wt.behind, wt.head = true, stream.Head()
	wt.caughtUp()
	for {
		event, err := stream.Next(ctx)
		if err != nil {
			return err
		}
		wt.apply(event)
		wt.caughtUp()
	}
}

// caughtUp reports, once for a connection, that the position reached what the
// Record held when the stream opened.
func (wt *watch) caughtUp() {
	if !wt.behind || wt.pos.After < wt.head {
		return
	}
	wt.behind = false
	if wt.w.CaughtUp != nil {
		wt.w.CaughtUp()
	}
}

// apply delivers an Event and moves the position past a stored one.
func (wt *watch) apply(event core.Event) {
	number := event.Head().Number
	if event.Class() == core.EventClassStored && number > 0 {
		// [DATA-LOSS] a stored Event at or before the position was applied already.
		if number <= wt.pos.After {
			return
		}
		wt.pos.After = number
	}
	if wt.w.Apply != nil {
		wt.w.Apply(event)
	}
}

// reset starts the Watch again from the start of the Record.
func (wt *watch) reset() {
	wt.pos = Position{}
	if wt.w.Reset != nil {
		wt.w.Reset()
	}
}

// wait sleeps the backoff, or until ctx ends, and doubles the backoff.
func (wt *watch) wait(ctx context.Context) error {
	timer := time.NewTimer(wt.backoff)
	defer timer.Stop()
	wt.backoff = min(wt.backoff*2, watchBackoffMax)
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// state reports a change of the connection.
func (wt *watch) state(s ConnState, err error) {
	if wt.w.State != nil {
		wt.w.State(s, err)
	}
}
