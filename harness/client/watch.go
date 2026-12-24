package client

import (
	"context"
	"errors"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// The waits between attempts to reconnect a Watch: the first, doubled after
// each failed attempt up to the last.
const (
	watchBackoffFirst = 200 * time.Millisecond
	watchBackoffMax   = 5 * time.Second
)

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
	client  *Client
	session string
	w       Watcher
	pos     Position
	// found says that the Session was there since the Watch last started over
	// because it was not.
	found bool
	// resets counts the times the Watch started over since a stream last held.
	resets  int
	backoff time.Duration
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
// once, and State hears of no lost connection. When the Record was replaced it
// calls Reset and starts again from its start.
//
// It returns ctx's error, or the error it gave up with: the Session is gone
// (LossSession), its Daemon is gone and no other could be had (ErrStart), or an
// Event is too large to read. A Session that is not found after a first success
// is looked for once more from the start, where a Record made again under the
// same ID is found.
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
	loss := LossOf(err)
	switch {
	case errors.Is(err, errMoved):
		return wt.move(ctx)
	case IsCode(err, contract.RuntimeCodeCannotResume):
		return wt.startOver(ctx, err)
	case loss == LossSession && wt.found:
		wt.found = false
		return wt.startOver(ctx, err)
	case loss == LossSession, errors.Is(err, ErrStart), errors.Is(err, errFrameTooLarge):
		wt.state(ConnStateLost, err)
		return err
	}
	return wt.again(ctx, err)
}

// again has the next attempt made after a wait.
func (wt *watch) again(ctx context.Context, err error) error {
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
	opened := time.Now()
	wt.found = true
	wt.pos.Epoch = stream.Epoch()
	wt.state(ConnStateConnected, nil)
	wt.behind, wt.head = true, stream.Head()
	wt.caughtUp()
	for {
		event, err := stream.Next(ctx)
		if err != nil {
			if time.Since(opened) > wt.backoff {
				wt.held()
			}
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

// held sets the waits back, as the stream brought something new or lived longer
// than the wait before the next attempt.
//
// [LIVENESS] a stream that opens and fails at once does not count, so the waits grow while a Daemon does that.
func (wt *watch) held() { wt.resets, wt.backoff = 0, watchBackoffFirst }

// apply delivers an Event and moves the position past a stored one.
func (wt *watch) apply(event core.Event) {
	now, again := contract.Advance(wt.pos.After, event.Class(), event.Head().Number)
	if again {
		// [DATA-LOSS] a stored Event at or before the position was applied already.
		return
	}
	if now > wt.pos.After {
		wt.pos.After = now
		wt.held()
	}
	if wt.w.Apply != nil {
		wt.w.Apply(event)
	}
}

// startOver makes the next attempt begin at the start of the Record: at once,
// or after a wait when no stream held since the last time.
func (wt *watch) startOver(ctx context.Context, err error) error {
	wt.resets++
	wt.pos = Position{}
	if wt.w.Reset != nil {
		wt.w.Reset()
	}
	if wt.resets == 1 {
		return nil
	}
	return wt.again(ctx, err)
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
