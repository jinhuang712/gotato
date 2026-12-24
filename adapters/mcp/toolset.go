// Package mcp supplies the tools of an MCP server to a Gotato Session as a
// models.ToolSet. One server is one ToolSet; its tools are "<name>.<tool>".
//
// The adapter is a Go module of its own, on the official MCP Go SDK, so a
// service that does not use MCP carries none of it. It builds tools only:
// resources, prompts, sampling, elicitation, OAuth and Gotato as an MCP
// server are not built. A tool that asks for input in the middle of a call gets
// no answer, and the call ends with a failed Tool Result. Progress
// notifications are the Tool's progress, and the server's instructions are the
// description when WithDescription is not set.
//
// Lifecycle. NewToolSet connects to nothing. The first resolution connects,
// and every Session that installs the same *ToolSet shares that one
// connection (for stdio, one subprocess). A connection that closes, or a
// session that the server forgot (it restarted and answers 404), is dropped
// and made again: a resolution or a call the server answered 404 is sent again
// once on the new session, since the server did not run it, and any other
// failed call is the caller's. The code that made the ToolSet closes it
// with Close, which ends the connection, the subprocess and, on Unix, what the
// subprocess started; a Session never closes it. A call of a tool that the
// server changed since it was listed, or took back, is refused and not sent. A
// connect is bounded (WithConnectTimeout, 10 seconds by
// default), runs outside the ToolSet's lock, and is shared: callers that
// arrive meanwhile wait for it, each only as long as its own context, and Close
// does not wait for it. A server that accepts the connection and never answers
// makes the ToolSet unavailable for that Run, not for every Session.
//
// The description is the server's instructions as they were at the first
// connect, and stays so across reconnects: it is part of the prompt, and a
// changing one would be a new prefix. It is empty until the first connect;
// WithDescription fixes it from the start. Every call passes the caller's ctx
// to the SDK, so canceling a Run cancels the call.
//
// A server behind a load balancer. A stateful MCP server keeps its sessions in
// the memory of one process, so a request that carries a session ID must reach
// that process. Behind a round-robin balancer with more than one replica, or
// during a rolling deploy while the old and the new process both answer, a
// request can reach a process that does not know the session and gets 404; the
// ToolSet starts a new session and tries once, and what still fails reaches
// the model as a tool error. Run a stateless server, or give the balancer
// session affinity.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// ToolSet is an MCP server as a models.ToolSet. Make one with NewToolSet and
// install it with core.WithToolSet or WithFoldedToolSet. It is safe for
// concurrent use.
type ToolSet struct {
	name string
	cfg  config
	conn *connection
	// progress maps the progress token of a call in flight to the Tool's
	// progress function; tokens counts them.
	progress sync.Map
	tokens   atomic.Uint64
}

var _ models.ToolSet = (*ToolSet)(nil)

// SkippedTool is a tool of the server that the ToolSet does not offer: the
// server's list is wrong about it, or the host's filter or rename left it out.
// One bad entry must not take the good tools of the server with it.
type SkippedTool struct {
	// Name is the tool's name as the server sent it; empty when it sent none.
	Name string
	// Reason says why the tool was left out.
	Reason string
}

// Skipped returns the tools that the last listing left out, and why. It is
// empty when the listing offered every tool, or when none has been read over
// the last connection.
func (s *ToolSet) Skipped() []SkippedTool {
	last := s.conn.last()
	if last == nil {
		return nil
	}
	listing := last.listing.Load()
	if listing == nil {
		return nil
	}
	return slices.Clone(listing.skipped)
}

// NewToolSet makes the ToolSet of one MCP server. It does not connect: the
// first resolution does, so a server that is down makes the ToolSet
// unavailable for a Run (the Session still starts) and not an error here.
func NewToolSet(name string, transport Transport, options ...ToolSetOption) (*ToolSet, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.Contains(name, ".") {
		return nil, fmt.Errorf("mcp: ToolSet name %q must be non-empty and contain no dot", name)
	}
	if transport == nil {
		return nil, errors.New("mcp: transport is nil")
	}
	s := &ToolSet{name: name, cfg: config{
		effects:        map[string]models.ToolEffect{},
		defaultEffect:  models.ToolEffectDestructive,
		connectTimeout: DefaultConnectTimeout,
	}}
	for _, option := range options {
		if option != nil {
			option(&s.cfg)
		}
	}
	for tool, effect := range s.cfg.effects {
		if !effect.Valid() {
			return nil, fmt.Errorf("mcp: unknown Effect %q for tool %q", effect, tool)
		}
	}
	if !s.cfg.defaultEffect.Valid() {
		return nil, fmt.Errorf("mcp: unknown default Effect %q", s.cfg.defaultEffect)
	}
	s.conn = &connection{transport: transport, timeout: s.cfg.connectTimeout, progress: s.forwardProgress}
	return s, nil
}

// Spec implements models.ToolSet.
func (s *ToolSet) Spec() models.ToolSetSpec {
	description := s.cfg.description
	if description == "" {
		if text := s.conn.instructions.Load(); text != nil {
			description = firstParagraph(*text)
		}
	}
	return models.ToolSetSpec{Name: s.name, Description: description}
}

// firstParagraph is the first paragraph of a server's instructions on one
// line: the catalog shows a description as one line, and what follows the
// first paragraph is for a model that already uses the tools.
func firstParagraph(text string) string {
	text = strings.ReplaceAll(strings.TrimSpace(text), "\r\n", "\n")
	first, _, _ := strings.Cut(text, "\n\n")
	return strings.Join(strings.Fields(first), " ")
}

// forwardProgress hands a progress notification to the call it belongs to.
func (s *ToolSet) forwardProgress(_ context.Context, req *sdk.ProgressNotificationClientRequest) {
	if req == nil || req.Params == nil {
		return
	}
	token, ok := req.Params.ProgressToken.(string)
	if !ok {
		return
	}
	registered, _ := s.progress.Load(token)
	report, ok := registered.(models.ToolProgressFunc)
	if !ok {
		return
	}
	text := strings.TrimSpace(req.Params.Message)
	if text == "" {
		text = fmt.Sprintf("%g", req.Params.Progress)
		if req.Params.Total > 0 {
			text += fmt.Sprintf("/%g", req.Params.Total)
		}
	}
	report(text)
}

// Tools implements models.ToolSet: it lists the server's tools. A failure
// leaves the ToolSet unavailable for the Run that asked, and its error leaves out
// the name of the ToolSet, which the caller has.
func (s *ToolSet) Tools(ctx context.Context) ([]models.Tool, error) {
	if last := s.conn.last(); last != nil {
		if kept := last.current(); kept != nil && time.Since(kept.readAt) < s.cfg.cacheTTL {
			return kept.tools(), nil
		}
	}
	var got *listing
	// A listing changes nothing on the server, so it may always be sent again.
	err := s.conn.on(ctx, gone, func(l *link) (err error) {
		got, err = s.read(ctx, l)
		return err
	})
	if err != nil {
		return nil, err
	}
	return got.tools(), nil
}

// PID is the process of the server while a stdio transport is connected to it,
// and 0 otherwise. A launcher such as npx does the server's work in a child of
// this process.
func (s *ToolSet) PID() int { return s.conn.pid() }

// Close ends the connection, and the subprocess of a stdio transport. The
// ToolSet is unusable afterwards. Close it when the service shuts down; a
// Session never does.
func (s *ToolSet) Close() error { return s.conn.close() }
