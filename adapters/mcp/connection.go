package mcp

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// connection owns the one link that the Sessions of a ToolSet share: it makes
// the link at the first use, makes another when that one is gone, and ends it.
type connection struct {
	// name is the ToolSet's, for the errors.
	name      string
	transport Transport
	// timeout bounds one connect; not above zero means no bound.
	timeout time.Duration
	// progress takes the server's progress notifications.
	progress func(context.Context, *sdk.ProgressNotificationClientRequest)
	// instructions is what the server said at the first connect, nil until
	// then.
	instructions atomic.Pointer[string]

	// mu guards the fields below. Nothing that waits for the server happens
	// under it.
	mu sync.Mutex
	// link is the last one made, nil until there is one; live says that it is
	// still in use.
	link   *link
	live   bool
	closed bool
	// connecting is the connect in flight, nil when none is.
	connecting *connectAttempt
}

// connectAttempt is one connect to the server. The caller that started it makes
// it; the others wait on done, each bounded by its own context.
type connectAttempt struct {
	done chan struct{}
	link *link
	err  error
	// abandoned says that the caller who started it went away before it ended,
	// so its error says nothing of the server.
	abandoned bool
}

// on runs step over the shared link, which it makes when there is none. A link
// that step finds gone is dropped, and step runs once more over a new one when
// again says that its error allows it.
func (c *connection) on(ctx context.Context, again func(error) bool, step func(*link) error) error {
	for attempt := 0; ; attempt++ {
		l, err := c.connect(ctx)
		if err != nil {
			return err
		}
		if err = step(l); err == nil {
			return nil
		}
		if gone(err) {
			c.drop(l)
		}
		if attempt > 0 || !again(err) || ctx.Err() != nil {
			return err
		}
	}
}

// gone reports whether err says the link cannot be used again: its connection
// closed, or the server answered 404 to its session's ID, as a restarted server
// does (MCP 2.5.3: the client then starts a new session).
func gone(err error) bool {
	return errors.Is(err, sdk.ErrConnectionClosed) || errors.Is(err, sdk.ErrSessionMissing)
}

// last returns the last link that was made, which may be gone, or nil.
func (c *connection) last() *link {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.link
}

// pid is the process of the live link, 0 when there is none.
func (c *connection) pid() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.live {
		return 0
	}
	return c.link.pid
}

// drop ends l, so that the next caller connects again.
func (c *connection) drop(l *link) {
	c.mu.Lock()
	if c.link == l {
		c.live = false
	}
	c.mu.Unlock()
	// The connection is gone, so there is no one to tell that its end failed.
	_ = l.session.Close()
}

// close ends the live link and every later connect.
func (c *connection) close() error {
	c.mu.Lock()
	live, l := c.live, c.link
	c.live, c.closed = false, true
	c.mu.Unlock()
	if !live {
		return nil
	}
	return l.session.Close()
}

func (c *connection) closedError() error { return fmt.Errorf("mcp %s: ToolSet is closed", c.name) }

// connect returns the live link, making it when there is none. A server that
// never answers holds neither another caller, who waits only as long as its own
// context, nor close.
func (c *connection) connect(ctx context.Context) (*link, error) {
	for {
		l, attempt, err := c.join(ctx)
		if attempt == nil {
			return l, err
		}
		select {
		case <-attempt.done:
		case <-ctx.Done():
			return nil, fmt.Errorf("mcp %s: connect: %w", c.name, ctx.Err())
		}
		if !attempt.abandoned || ctx.Err() != nil {
			return attempt.link, attempt.err
		}
	}
}

// join returns the live link, or the connect in flight. When there is neither,
// this caller makes the connect, and gets it back ended.
func (c *connection) join(ctx context.Context) (*link, *connectAttempt, error) {
	c.mu.Lock()
	if c.closed || c.live || c.connecting != nil {
		defer c.mu.Unlock()
		if c.closed {
			return nil, nil, c.closedError()
		}
		if c.live {
			return c.link, nil, nil
		}
		return nil, c.connecting, nil
	}
	attempt := &connectAttempt{done: make(chan struct{})}
	c.connecting = attempt
	c.mu.Unlock()
	c.make(ctx, attempt)
	return nil, attempt, nil
}

// make makes the connect that this caller started, and wakes the callers that
// wait for it.
func (c *connection) make(ctx context.Context, attempt *connectAttempt) {
	defer close(attempt.done)
	l, err := c.dial(ctx)
	attempt.link, attempt.err = l, err
	attempt.abandoned = err != nil && ctx.Err() != nil

	c.mu.Lock()
	c.connecting = nil
	// close may have come while this was connecting: then nothing keeps the link.
	late := err == nil && c.closed
	if err == nil && !late {
		c.link, c.live = l, true
	}
	c.mu.Unlock()
	if late {
		attempt.link, attempt.err = nil, c.closedError()
		// [LIVENESS] the end of a subprocess takes seconds, so it is not waited for under the lock.
		_ = l.session.Close()
	}
}

// dial makes one link, bounded by the connect timeout and by ctx.
func (c *connection) dial(ctx context.Context) (*link, error) {
	// The SDK keeps the context of Connect for the requests it sends later on
	// its own (the standalone stream, the DELETE on close). So the caller's end
	// ends the dial, and nothing else of its context goes with it.
	// [SECURITY] the link outlives this caller, so the caller's values (an end user's token) must not reach it.
	dialCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer context.AfterFunc(ctx, cancel)()
	if c.timeout > 0 {
		var stop context.CancelFunc
		dialCtx, stop = context.WithTimeout(dialCtx, c.timeout)
		defer stop()
	}
	l := &link{}
	client := sdk.NewClient(&sdk.Implementation{Name: "gotato", Version: clientVersion}, &sdk.ClientOptions{
		ToolListChangedHandler: func(context.Context, *sdk.ToolListChangedRequest) { l.changed.Add(1) },
		// A server that asks for input in the middle of a call gets no answer:
		// there is no user and no model to ask. The SDK's automatic answer is
		// off, and the call ends with a failed Tool Result (needsInput).
		MultiRoundTrip:              &sdk.MultiRoundTripOptions{Disabled: true},
		ProgressNotificationHandler: c.progress,
	})
	transport := c.transport()
	session, err := connectWithin(dialCtx, client, transport)
	if err != nil {
		return nil, fmt.Errorf("mcp %s: connect: %w", c.name, err)
	}
	l.session = session
	if command, ok := transport.(*commandTransport); ok && command.Command.Process != nil {
		l.pid = command.Command.Process.Pid
	}
	if init := session.InitializeResult(); init != nil {
		// The first connect's instructions are kept: the description is part of
		// the prompt, and a server that restarts with other words must not
		// change it between two Turns.
		c.instructions.CompareAndSwap(nil, &init.Instructions)
	}
	return l, nil
}

// clientVersion is the version the adapter tells a server. The protocol wants
// one, and the adapter does not know the release it is part of.
const clientVersion = "0"

// connectWithin connects client over transport, for as long as ctx allows. The
// SDK does not always end a connect when its context ends (a streamable HTTP
// transport's request has a context of its own), so the connect runs on its own
// goroutine and the wait ends with ctx.
func connectWithin(ctx context.Context, client *sdk.Client, transport sdk.Transport) (*sdk.ClientSession, error) {
	type connected struct {
		session *sdk.ClientSession
		err     error
	}
	// [LIVENESS] the buffered channel lets a connect that ends after the wait deliver and be closed, not leak.
	out := make(chan connected, 1)
	go func() {
		session, err := client.Connect(ctx, transport, nil)
		out <- connected{session, err}
	}()
	select {
	case got := <-out:
		return got.session, got.err
	case <-ctx.Done():
		go func() {
			if late := <-out; late.err == nil {
				_ = late.session.Close()
			}
		}()
		return nil, ctx.Err()
	}
}
