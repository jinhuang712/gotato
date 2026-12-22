// Package mcp supplies the tools of an MCP server to a Gotato Session as a
// models.ToolSet. One server is one ToolSet; its tools are "<name>.<tool>".
//
// The adapter is a Go module of its own, on the official MCP Go SDK, so a
// service that does not use MCP carries none of it. It builds tools only:
// resources, prompts, sampling, elicitation, OAuth and Gotato as an MCP
// server are not built (FEATURES.md → Not planned). A tool that asks for input in
// the middle of a call gets no answer, and the call ends with a failed Tool
// Result. Progress notifications are the Tool's progress, and the server's
// instructions are the description when WithDescription is not set.
//
// Lifecycle. NewToolSet connects to nothing. The first resolution connects,
// and every Session that installs the same *ToolSet shares that one
// connection (for stdio, one subprocess). A connection that closes, or a
// session that the server forgot (it restarted and answers 404), is dropped
// and made again: a resolution or a call the server answered 404 is sent again
// once on the new session, since the server did not run it, and any other
// failed call is the caller's. The code that made the ToolSet closes it
// with Close, which ends the connection and the subprocess; a Session never
// closes it. A connect is bounded (WithConnectTimeout, 10 seconds by
// default), runs outside the ToolSet's lock, and is shared: callers that
// arrive meanwhile wait for it, each only as long as its own context, and Close
// does not wait for it. A server that accepts the connection and never answers
// makes the ToolSet unavailable for that Run, not for every Session.
//
// The description is the server's instructions as they were at the first
// connect, and stays so across reconnects: it is part of the prompt, and a
// changing one would be a new prefix. It is empty until the first connect;
// WithDescription fixes it from the start. Every call passes the caller's ctx to the SDK, so canceling a
// Run cancels the call.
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

// ToolSetOption configures a ToolSet.
type ToolSetOption func(*config)

type config struct {
	description string
	effects     map[string]models.ToolEffect
	// defaultEffect is the Effect of a tool with no annotations, when
	// hasDefaultEffect.
	defaultEffect    models.ToolEffect
	hasDefaultEffect bool
	filter           func(*sdk.Tool) bool
	rename           func(string) string
	sequentialWrites bool
	cacheTTL         time.Duration
	// connectTimeout bounds one connect (the transport and the initialize
	// exchange); not above zero means no bound.
	connectTimeout time.Duration
}

// DefaultConnectTimeout is the bound of one connect when WithConnectTimeout
// is not given.
const DefaultConnectTimeout = 10 * time.Second

// WithConnectTimeout bounds one connect to the server: the transport and the
// initialize exchange. A server that accepts the connection and never answers
// ends the connect with an error after d, and the ToolSet is unavailable for
// that Run. The default is DefaultConnectTimeout; zero or less means no bound
// (the caller's context still ends it).
func WithConnectTimeout(d time.Duration) ToolSetOption {
	return func(c *config) { c.connectTimeout = d }
}

// WithDescription sets the ToolSet's description, which the catalog shows.
func WithDescription(text string) ToolSetOption {
	return func(c *config) { c.description = text }
}

// WithToolEffect sets the Effect of one tool (by its name on the server),
// replacing the one its annotations give.
func WithToolEffect(tool string, effect models.ToolEffect) ToolSetOption {
	return func(c *config) { c.effects[tool] = effect }
}

// WithDefaultEffect sets the Effect of a tool whose server sent no annotations
// at all (a tool with annotations that declare nothing is not that tool: the
// MCP defaults give it destructive). The order is WithToolEffect, then the
// annotations, then WithDefaultEffect, then destructive. A server that sends
// no annotations hides every tool under WithMaxEffect unless this sets one;
// set it only for a server whose tools you know.
func WithDefaultEffect(effect models.ToolEffect) ToolSetOption {
	return func(c *config) { c.defaultEffect, c.hasDefaultEffect = effect, true }
}

// WithToolFilter keeps out the tools for which keep returns false; Skipped
// reports each with the reason "filtered". keep sees the tool as the server
// sent it, under the server's own name, before any rename. A panic in keep
// leaves that tool out (Skipped says so) and does not reach the caller.
func WithToolFilter(keep func(*sdk.Tool) bool) ToolSetOption {
	return func(c *config) { c.filter = keep }
}

// WithToolRename changes the name the Model sees: rename gets the server's
// name and returns the new one. Only that name changes: WithToolEffect and
// WithToolFilter, and the call to the server, keep the server's own name. A
// new name that another tool already has, or an empty one, leaves the tool out
// and Skipped reports it; so does a panic in rename.
func WithToolRename(rename func(string) string) ToolSetOption {
	return func(c *config) { c.rename = rename }
}

// WithSequentialWrites marks every tool whose Effect is above read as
// Sequential, so it never runs beside another Tool of its Turn when the
// Session allows parallel Tools (MaxParallelTools above 1). Tools of the
// adapter are not Sequential by default, and the core groups Tools without
// looking at their Effect.
func WithSequentialWrites() ToolSetOption {
	return func(c *config) { c.sequentialWrites = true }
}

// WithListCache keeps a tool list for ttl, so a Run that resolves the ToolSet
// does not ask the server for it again unless the server sent list_changed or
// the ToolSet connected again since the list was read.
// The default 0 asks the server at every resolution (one request per Run),
// which sees a change even when the server cannot notify.
func WithListCache(ttl time.Duration) ToolSetOption {
	return func(c *config) { c.cacheTTL = ttl }
}

// ToolSet is an MCP server as a models.ToolSet. Make one with NewToolSet and
// install it with core.WithToolSet or WithFoldedToolSet. It is safe for
// concurrent use.
type ToolSet struct {
	name      string
	cfg       config
	transport Transport
	client    *sdk.Client
	// gen counts what makes a kept list stale: the server's list_changed, and
	// every new connection, since a change while none was open sent nothing.
	gen atomic.Uint64
	// progress maps the progress token of a call in flight to the Tool's
	// progress function; tokens counts them.
	progress sync.Map
	tokens   atomic.Uint64
	// instructions is what the server said at initialize, kept after the
	// connection is dropped.
	instructions atomic.Pointer[string]

	connMu  sync.Mutex
	session *sdk.ClientSession
	// pid is the process of session, 0 when it has none here.
	pid    int
	closed bool
	// connecting is the connect in flight, shared by the callers that wait for
	// it; nil when none is.
	connecting *connectAttempt

	cacheMu  sync.Mutex
	cached   []models.Tool
	cachedAt time.Time
	// cachedGen is the gen the kept list was read at.
	cachedGen uint64
	haveList  bool
	skipped   []SkippedTool
}

// SkippedTool is a tool of the server that the ToolSet left out of its tools
// because the server's list is wrong about it: one bad entry must not take the
// good tools of the server with it.
type SkippedTool struct {
	// Name is the tool's name as the server sent it; empty when it sent none.
	Name string
	// Reason says why the tool was left out.
	Reason string
}

// Skipped returns the tools that the last listing left out, and why. It is
// empty when the server's list was sound or has not been read yet.
func (s *ToolSet) Skipped() []SkippedTool {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	return slices.Clone(s.skipped)
}

var _ models.ToolSet = (*ToolSet)(nil)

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
	s := &ToolSet{name: name, transport: transport, cfg: config{
		effects:        map[string]models.ToolEffect{},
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
	if s.cfg.hasDefaultEffect && !s.cfg.defaultEffect.Valid() {
		return nil, fmt.Errorf("mcp: unknown default Effect %q", s.cfg.defaultEffect)
	}
	s.client = sdk.NewClient(&sdk.Implementation{Name: "gotato", Version: "0"}, &sdk.ClientOptions{
		ToolListChangedHandler: func(context.Context, *sdk.ToolListChangedRequest) { s.gen.Add(1) },
		// A server that asks for input in the middle of a call gets no answer:
		// there is no user and no model to ask. The SDK's automatic answer is
		// off, and the call ends with a failed Tool Result (see Execute).
		MultiRoundTrip:              &sdk.MultiRoundTripOptions{Disabled: true},
		ProgressNotificationHandler: s.forwardProgress,
	})
	return s, nil
}

// Spec implements models.ToolSet.
func (s *ToolSet) Spec() models.ToolSetSpec {
	description := s.cfg.description
	if description == "" {
		if text := s.instructions.Load(); text != nil {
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
	report, ok := s.progress.Load(token)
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
	report.(models.ToolProgressFunc)(text)
}

// Tools implements models.ToolSet: it lists the server's tools. A failure
// leaves the ToolSet unavailable for the Run that asked.
func (s *ToolSet) Tools(ctx context.Context) ([]models.Tool, error) {
	if tools, ok := s.fromCache(); ok {
		return tools, nil
	}
	// A failed listing changes nothing, so a list_changed it followed still
	// stands.
	listed, gen, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	tools := make([]models.Tool, 0, len(listed))
	var skipped []SkippedTool
	seen := make(map[string]bool, len(listed))
	offered := make(map[string]bool, len(listed))
	for _, t := range listed {
		name, skip := s.vetTool(t, seen, offered)
		if skip != nil {
			skipped = append(skipped, *skip)
			continue
		}
		tools = append(tools, newTool(s, t, name))
	}
	s.cacheMu.Lock()
	// [CONCURRENCY] a slow listing that began before a change must not replace a list read after it.
	if gen >= s.cachedGen {
		s.cached, s.cachedAt, s.cachedGen, s.haveList, s.skipped = tools, time.Now(), gen, true, skipped
	}
	s.cacheMu.Unlock()
	return slices.Clone(tools), nil
}

// callFilter runs the host's filter; a panic in it is reported, not raised.
// (The core's callHost is not exported, so the guard is repeated here.)
func callFilter(filter func(*sdk.Tool) bool, t *sdk.Tool) (keep, panicked bool) {
	defer func() {
		if recover() != nil {
			keep, panicked = false, true
		}
	}()
	return filter(t), false
}

// callRename runs the host's rename; a panic in it is reported, not raised.
func callRename(rename func(string) string, name string) (renamed string, panicked bool) {
	defer func() {
		if recover() != nil {
			renamed, panicked = "", true
		}
	}()
	return rename(name), false
}

func (s *ToolSet) fromCache() ([]models.Tool, bool) {
	if s.cfg.cacheTTL <= 0 {
		return nil, false
	}
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	if !s.haveList || s.cachedGen != s.gen.Load() || time.Since(s.cachedAt) >= s.cfg.cacheTTL {
		return nil, false
	}
	return slices.Clone(s.cached), true
}

// list reads every page of the server's tools, and the gen they are at. A
// closed connection, or a session the server forgot, is made again once,
// since listing changes nothing.
func (s *ToolSet) list(ctx context.Context) ([]*sdk.Tool, uint64, error) {
	for attempt := 0; ; attempt++ {
		session, err := s.connect(ctx)
		if err != nil {
			return nil, 0, err
		}
		// Read after the connect, which counts itself, so the first list is kept.
		gen := s.gen.Load()
		tools, listErr := collectTools(ctx, session)
		if listErr == nil {
			return tools, gen, nil
		}
		s.drop(session, listErr)
		if attempt > 0 || !gone(listErr) || ctx.Err() != nil {
			return nil, 0, fmt.Errorf("mcp %s: list tools: %w", s.name, listErr)
		}
	}
}

// collectTools reads every page of session's tools, and stops at the first error.
func collectTools(ctx context.Context, session *sdk.ClientSession) ([]*sdk.Tool, error) {
	var tools []*sdk.Tool
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			return tools, err
		}
		tools = append(tools, tool)
	}
	return tools, nil
}

// dial makes one connection, bounded by the connect timeout. timedOut says the
// bound ended it, which is the server's doing and not the caller's. pid is the
// process it started, 0 when it started none.
func (s *ToolSet) dial(ctx context.Context) (session *sdk.ClientSession, pid int, timedOut bool, err error) {
	// The connection is shared by every caller and outlives the one that
	// made it, and the SDK keeps the context of Connect for the requests it
	// sends later on its own (the standalone stream, the DELETE on close). So
	// the dial runs in a context with no values: the caller's end ends the
	// dial, but its values (an end user's token) never reach the connection.
	// [SECURITY] the connection outlives this caller, so the caller's values (an end user's token) must not reach it.
	dialCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer context.AfterFunc(ctx, cancel)()
	if s.cfg.connectTimeout > 0 {
		var stop context.CancelFunc
		dialCtx, stop = context.WithTimeout(dialCtx, s.cfg.connectTimeout)
		defer stop()
	}
	// The SDK does not always end a connect when its context ends (a streamable
	// HTTP transport's request has a context of its own), so the connect runs
	// on its own goroutine and the wait ends with dialCtx. A connect that
	// finishes after that is closed.
	type dialed struct {
		session *sdk.ClientSession
		err     error
	}
	// [LIVENESS] the buffered channel lets a connect that finishes after the wait ended deliver and be closed, not leak.
	out := make(chan dialed, 1)
	transport := s.transport()
	go func() {
		session, err := s.client.Connect(dialCtx, transport, nil)
		out <- dialed{session, err}
	}()
	select {
	case got := <-out:
		session, err = got.session, got.err
	case <-dialCtx.Done():
		go func() {
			if got := <-out; got.session != nil {
				_ = got.session.Close()
			}
		}()
		err = dialCtx.Err()
	}
	if err != nil {
		timedOut = ctx.Err() == nil && dialCtx.Err() != nil
		return nil, 0, timedOut, fmt.Errorf("mcp %s: connect: %w", s.name, err)
	}
	if init := session.InitializeResult(); init != nil {
		// The first connect's instructions are kept: the description is part of
		// the prompt, and a server that restarts with other words must not
		// change it between two Turns.
		instructions := init.Instructions
		s.instructions.CompareAndSwap(nil, &instructions)
	}
	return session, pidOf(transport), false, nil
}

// pidOf is the process that a connected transport started, 0 when it started
// none.
func pidOf(transport sdk.Transport) int {
	if command, ok := transport.(*sdk.CommandTransport); ok && command.Command.Process != nil {
		return command.Command.Process.Pid
	}
	return 0
}

// PID is the process of the server while a stdio transport is connected to it,
// and 0 otherwise. A launcher such as npx does the server's work in a child of
// this process.
func (s *ToolSet) PID() int {
	s.connMu.Lock()
	defer s.connMu.Unlock()
	if s.session == nil {
		return 0
	}
	return s.pid
}

// gone reports whether err says the session cannot be used again: its
// connection closed, or the server answered 404 to its ID, as a restarted
// server does (MCP §2.5.3: the client then starts a new session).
func gone(err error) bool {
	return errors.Is(err, sdk.ErrConnectionClosed) || errors.Is(err, sdk.ErrSessionMissing)
}

// drop forgets a session whose connection is gone, so the next call connects
// again.
func (s *ToolSet) drop(session *sdk.ClientSession, cause error) {
	if !gone(cause) {
		return
	}
	s.connMu.Lock()
	if s.session == session {
		s.session = nil
	}
	s.connMu.Unlock()
	_ = session.Close()
}

// Close ends the connection, and the subprocess of a stdio transport. The
// ToolSet is unusable afterwards. Close it when the service shuts down; a
// Session never does.
func (s *ToolSet) Close() error {
	s.connMu.Lock()
	s.closed = true
	session := s.session
	s.session = nil
	s.connMu.Unlock()
	if session == nil {
		return nil
	}
	return session.Close()
}
