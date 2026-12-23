package mcp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"sync"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// HTTPOption configures StreamableHTTP.
type HTTPOption func(*httpConfig)

type httpConfig struct {
	client *http.Client
}

// WithHTTPClient sets the HTTP client of a streamable HTTP transport, for
// timeouts, a proxy, or a RoundTripper that adds an Authorization header. Do not set
// http.Client.Timeout: it cuts the standalone SSE stream. Use
// Transport.ResponseHeaderTimeout and the Run's context instead.
func WithHTTPClient(client *http.Client) HTTPOption {
	return func(c *httpConfig) { c.client = client }
}

// StreamableHTTP connects to an MCP endpoint over streamable HTTP. Gotato uses
// it statelessly: no state of the server is kept for a Gotato Session, so any
// Instance can make any call.
func StreamableHTTP(endpoint string, options ...HTTPOption) Transport {
	var cfg httpConfig
	for _, option := range options {
		option(&cfg)
	}
	return func() sdk.Transport {
		return &sdk.StreamableClientTransport{
			Endpoint:   endpoint,
			HTTPClient: cfg.client,
		}
	}
}

// StdioCommand starts a command and speaks MCP over its stdin and stdout. The
// subprocess belongs to the ToolSet and is shared by its Sessions. newCmd is
// called at every connect and must return a new *exec.Cmd, which also sets the
// command's environment and working directory:
//
//	mcp.StdioCommand(func() *exec.Cmd { return exec.Command("server", "--stdio") })
//
// On Unix the command leads a process group of its own, unless newCmd set
// SysProcAttr, and what it started ends with the connection.
func StdioCommand(newCmd func() *exec.Cmd) Transport {
	return func() sdk.Transport { return &commandTransport{sdk.CommandTransport{Command: newCmd()}} }
}

// commandTransport is the SDK's, with the end of what the command started.
type commandTransport struct{ sdk.CommandTransport }

// Connect implements sdk.Transport.
func (t *commandTransport) Connect(ctx context.Context) (sdk.Connection, error) {
	grouped := ownGroup(t.Command)
	conn, err := t.CommandTransport.Connect(ctx)
	if err != nil || !grouped {
		return conn, err
	}
	end := sync.OnceFunc(func() { endGroup(t.Command.Process.Pid) })
	return &groupConnection{Connection: conn, end: end}, nil
}

// groupConnection is a connection to the command that leads a process group.
type groupConnection struct {
	sdk.Connection

	end func()
}

// Close implements sdk.Connection.
func (c *groupConnection) Close() error {
	err := c.Connection.Close()
	// [LIVENESS] a launcher such as npx does the server's work in a child, which the SDK does not end.
	c.end()
	return err
}

// connectAttempt is one connect to the server. The caller that started it
// makes it; the others wait on done, each bounded by its own context.
type connectAttempt struct {
	done     chan struct{}
	session  *sdk.ClientSession
	pid      int
	err      error
	timedOut bool
}

// connect returns the shared session, making it when there is none. The
// network connect runs outside the lock, bounded by the connect timeout, so a
// server that never answers holds neither another caller (each waits only as
// long as its own context) nor Close.
func (s *ToolSet) connect(ctx context.Context) (*sdk.ClientSession, error) {
	for {
		s.connMu.Lock()
		if s.closed {
			s.connMu.Unlock()
			return nil, fmt.Errorf("mcp %s: ToolSet is closed", s.name)
		}
		if s.session != nil {
			session := s.session
			s.connMu.Unlock()
			return session, nil
		}
		if attempt := s.connecting; attempt != nil {
			s.connMu.Unlock()
			session, retry, err := s.waitConnect(ctx, attempt)
			if retry {
				continue
			}
			return session, err
		}
		attempt := &connectAttempt{done: make(chan struct{})}
		s.connecting = attempt
		s.connMu.Unlock()
		return s.makeConnect(ctx, attempt)
	}
}

// waitConnect waits for the connect another caller started, as long as ctx
// allows. retry says the attempt failed on its starter's context, so this
// caller should connect again on its own.
func (s *ToolSet) waitConnect(ctx context.Context, attempt *connectAttempt) (session *sdk.ClientSession, retry bool, err error) {
	select {
	case <-attempt.done:
	case <-ctx.Done():
		return nil, false, fmt.Errorf("mcp %s: connect: %w", s.name, ctx.Err())
	}
	if attempt.err == nil {
		return attempt.session, false, nil
	}
	// The attempt failed on its starter's context, not on the server:
	// try again on this caller's own.
	if ctx.Err() == nil && (errors.Is(attempt.err, context.Canceled) || errors.Is(attempt.err, context.DeadlineExceeded)) && !attempt.timedOut {
		return nil, true, nil
	}
	return nil, false, attempt.err
}

// makeConnect makes the connect this caller started, outside the lock, then
// keeps its session under the lock and wakes the callers that wait for it.
func (s *ToolSet) makeConnect(ctx context.Context, attempt *connectAttempt) (*sdk.ClientSession, error) {
	attempt.session, attempt.pid, attempt.timedOut, attempt.err = s.dial(ctx)

	s.connMu.Lock()
	s.connecting = nil
	if attempt.err == nil && s.closed {
		// Close came while connecting: nothing keeps this session.
		_ = attempt.session.Close()
		attempt.session, attempt.err = nil, fmt.Errorf("mcp %s: ToolSet is closed", s.name)
	}
	if attempt.err == nil {
		s.session, s.pid = attempt.session, attempt.pid
		s.cache.gen.Add(1)
	}
	s.connMu.Unlock()
	close(attempt.done)
	return attempt.session, attempt.err
}
