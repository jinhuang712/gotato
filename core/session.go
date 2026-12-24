package core

import (
	"context"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// SessionStatus is where a live Session is in its life: idle while it waits
// for a Run, busy during one, then closing and closed.
type SessionStatus string

// The statuses of a live Session. NewSession returns an idle one, so nobody
// sees it created. It is busy during a Run or an InspectContext, and ends
// closing, then closed.
const (
	SessionStatusCreated SessionStatus = "created"
	SessionStatusIdle    SessionStatus = "idle"
	SessionStatusBusy    SessionStatus = "busy"
	SessionStatusClosing SessionStatus = "closing"
	SessionStatusClosed  SessionStatus = "closed"
)

// Session is a live Session: one conversation running one Agent. Prompt,
// Continue, Steer, Interrupt, FollowUp and Abort drive its Loop; Pause and
// Resume hold its Run and let it go on; Subscribe and SubscribeRun stream its
// Events; Status and Done report its life; Tools and InspectContext show what
// its next Turn would send.
//
// The Runner builds one from a record.Record when a Run needs it and closes it
// when the Run is over. The Record stays the truth.
type Session struct {
	// def is what the Agent gave, which nothing changes once the Session runs,
	// so it has no lock.
	def sessionDef
	// life is the Session's life: its commands, the admission of a Run and its
	// close.
	life *sessionLife
	// run is the Run in flight.
	run sessionRun
	// events is the Session's stored Events: the Journal, what is staged, the
	// numbers and the Feed.
	events sessionEvents
	// history is the committed history, such as a record.Record, and its size.
	history sessionHistory
	// tools is the Tool registry, whose view any goroutine may read.
	tools *toolRegistry
	// inbox holds the messages that wait for a Run (Steer, FollowUp, Interrupt,
	// notice), and the keys that pause it.
	inbox *inbox
	// host is what the host set through options.
	host sessionHost
}

// sessionDef is what the Agent gave the Session: its Model and instruction,
// the Context builder, the extensions, the limits, and the Sampling and cache
// key every model call carries. Nothing changes it after NewSession.
type sessionDef struct {
	id          models.SessionID
	model       models.Model
	instruction string
	extensions  extensionSet
	limits      Limits
	// spillPage is the page size of the Session's ReadBack, the line past which
	// a Tool Result is spilled; 0 with none, and then nothing is spilled.
	spillPage int
	// sampling is the Session's own override of the Model's default Sampling, and
	// cacheKey is sent unchanged with every model call.
	sampling       models.Sampling
	cacheKey       string
	contextBuilder ContextBuilder
}

// sessionHost is what the host asked of the Session through options.
type sessionHost struct {
	// onRunStart is called with the ID of each Run as it starts (withRunStart).
	onRunStart func(models.RunID)
	// ownsInbox says that the inbox is the host's (withInbox), and outlives the
	// Session.
	ownsInbox bool
	// requestID is the caller's request identifier, recorded in RunStarted.
	requestID string
}

// NewSession builds a live Session from an Agent's parts, given as options, and
// starts it. A Model is required. The Session takes its ID from its Transcript
// when the Transcript declares one (Capabilities.ID, as a record.Record does),
// and generates one otherwise. A single-valued option given twice fails with
// invalid_argument, naming it, and so does a Transcript that declares Durable
// without a Journal and Events. Close it when it is no longer needed.
//
// ctx covers the work NewSession does before the Session exists: resolving
// the ToolSets installed active and the ones the Session's earlier Runs
// activated. When ctx ends first, it fails with canceled or deadline_exceeded
// and builds nothing. ctx does not outlive the call; the Session's own Runs
// take their contexts as before.
func NewSession(ctx context.Context, options ...SessionOption) (*Session, error) {
	if err := ctx.Err(); err != nil {
		e := runtimeError(codeForContext(err), "NewSession", "context ended", err)
		e.NotRun = true
		return nil, e
	}
	cfg := sessionConfig{}
	if err := cfg.apply(options); err != nil {
		return nil, err
	}
	if cfg.model == nil {
		return nil, runtimeError(models.CodeInvalidArgument, "NewSession", "a Model is required", nil)
	}
	cfg.limits = cfg.limits.withDefaults()
	spillPage, err := cfg.installReadBack()
	if err != nil {
		return nil, err
	}
	if err := cfg.overModelSampling(); err != nil {
		return nil, err
	}
	caps, err := cfg.transcriptCapabilities()
	if err != nil {
		return nil, err
	}
	registry, err := newToolRegistry(ctx, &cfg)
	if err != nil {
		return nil, err
	}
	if cfg.contextBuilder == nil {
		cfg.contextBuilder = FullHistoryContext()
	}
	s := assemble(&cfg, caps, spillPage, registry)
	s.def.extensions.report = s.reportExtension
	go s.loop()
	return s, nil
}

// assemble builds the Session's parts from cfg, the Transcript's caps, the
// ReadBack's spillPage and the Tool registry.
func assemble(cfg *sessionConfig, caps Capabilities, spillPage int, registry *toolRegistry) *Session {
	id := sessionIDFor(caps)
	s := &Session{
		def: sessionDef{
			id: id, model: cfg.model, instruction: cfg.instruction, extensions: cfg.extensions, limits: cfg.limits,
			spillPage: spillPage, sampling: cfg.sampling, cacheKey: cfg.cacheKey, contextBuilder: cfg.contextBuilder,
		},
		life:    newSessionLife(),
		tools:   registry,
		history: newSessionHistory(cfg.transcript),
		inbox:   cfg.inbox,
		host:    sessionHost{onRunStart: cfg.onRunStart, ownsInbox: cfg.inbox != nil, requestID: cfg.requestID},
	}
	s.initEvents(cfg, caps)
	if s.inbox == nil {
		s.inbox = &inbox{}
	}
	s.inbox.limitTo(cfg.limits)
	return s
}

// sessionIDFor returns the ID the Transcript declares, or a new one.
func sessionIDFor(caps Capabilities) models.SessionID {
	id := models.SessionID(nextID("session"))
	if caps.ID != "" {
		id = models.SessionID(caps.ID)
	}
	return id
}

// initEvents sets up the Session's Journal and Feed from cfg and the
// Transcript's caps.
func (s *Session) initEvents(cfg *sessionConfig, caps Capabilities) {
	if caps.Journal != nil {
		s.events.journal = caps.Journal
	} else {
		// A Transcript that keeps no Events: they are numbered in memory,
		// after the last number of a Feed the host shares with other Runs.
		journal := &memoryJournal{}
		if cfg.feed != nil {
			journal.last = cfg.feed.lastNumber()
		}
		s.events.journal = journal
	}
	s.events.feed = cfg.feed
	// A host's Feed is sent its stored Events by the host's Journal; the
	// Session sends only those it numbers itself (see sessionEvents.sendStored).
	s.events.sendStored = cfg.feed == nil || caps.Journal == nil
	if s.events.feed == nil {
		s.events.feed = newFeed(caps.Events)
		s.events.ownFeed = true
	}
}

// sessionCommand is a Prompt or Continue handed to the Session goroutine; the
// goroutine answers on result.
type sessionCommand struct {
	// operation names the call for its errors: "Prompt" or "Continue".
	operation string
	ctx       context.Context
	// prompt is the message the Run starts with, nil for a Continue.
	prompt *control
	result chan promptResponse
}

// promptResponse is the answer to a sessionCommand.
type promptResponse struct {
	result RunResult
	err    error
}

// ID is the Session's ID.
func (s *Session) ID() models.SessionID { return s.def.id }

// Status is where the Session is in its life. It reports
// SessionStatusClosing as soon as Close is requested, until the Session is
// closed.
func (s *Session) Status() SessionStatus { return s.life.status() }

// Done returns a channel that is closed once the Session has closed: after
// Close, when no Run is left and the Session has stopped accepting messages.
func (s *Session) Done() <-chan struct{} { return s.life.done }

// Subscribe starts a Subscription to the Session's stored Events and deltas,
// from now on, across Runs. Subscribe before the first Prompt to see
// everything. A subscriber that reads slowly slows only itself: the Session
// never waits for it.
func (s *Session) Subscribe(ctx context.Context, options ...SubscribeOption) (Subscription, error) {
	return s.events.feed.Subscribe(ctx, options...)
}

// published returns how many Events the Session has published: its stored
// Events and its deltas. A test that reads a Subscription compares it with how
// many it has read, to know that it has seen everything.
func (s *Session) published() uint64 { return s.events.feed.published() }

// SubscribeRun starts a Subscription to the next Run that starts: its Events
// and deltas, from its RunStarted to its RunEnded, with the same numbers the
// Session's stream gives them. Call it before Prompt.
func (s *Session) SubscribeRun(ctx context.Context) (Subscription, error) {
	return s.events.feed.Subscribe(ctx, SubscribeNextRun()...)
}

// Prompt appends message as the user's Message and runs it to a settled
// RunResult. It blocks until the Run ends. It returns CodeBusy at once when a
// Run is already in flight, and an error of CodeSessionClosing or
// CodeSessionClosed after Close. Canceling ctx aborts the Run, and Prompt
// then returns the Run's settled result, with status canceled or
// deadline_exceeded, once the Run has ended under ctx.
func (s *Session) Prompt(ctx context.Context, message models.Message) (RunResult, error) {
	return s.runPrompt(ctx, newControl(message, MessageSourcePrompt))
}

// runPrompt starts a Run with c, a message that does not wait: with a Run in
// flight it is refused at once.
func (s *Session) runPrompt(ctx context.Context, c control) (RunResult, error) {
	if err := validateUserMessage(c.message, "Prompt"); err != nil {
		return RunResult{}, err
	}
	return s.submit(sessionCommand{operation: "Prompt", ctx: ctx, prompt: &c})
}

// Continue runs the Loop without appending a user Message. It is valid only
// when the committed transcript already ends in a Model-continuable state.
func (s *Session) Continue(ctx context.Context) (RunResult, error) {
	return s.submit(sessionCommand{operation: "Continue", ctx: ctx})
}

// submit takes the admission token, hands a command to the Session goroutine
// and waits for its RunResult. Only one Run is admitted at a time (CodeBusy).
func (s *Session) submit(cmd sessionCommand) (RunResult, error) {
	cmd.result = make(chan promptResponse, 1)
	if err := s.admit(cmd); err != nil {
		return RunResult{}, err
	}
	if s.host.ownsInbox {
		// [DATA-LOSS] the host takes the inbox back as this returns, and a Run that still goes would lose what waits in it, and its result.
		response := <-cmd.result
		return response.result, response.err
	}
	return settled(cmd)
}

// admit takes the admission token and hands cmd to the Session goroutine,
// which gives the token back once the Run ends. When it returns an error,
// nothing was handed over.
func (s *Session) admit(cmd sessionCommand) error {
	// A context that has ended admits nothing: without the check the select
	// below picks at random between sending the command and giving up.
	if err := cmd.ctx.Err(); err != nil {
		return notRunBeforeAdmission(err, cmd.operation)
	}
	if err := s.life.take(cmd.operation); err != nil {
		return err
	}
	select {
	case s.life.commands <- cmd:
		return nil
	case <-cmd.ctx.Done():
		s.life.giveBack()
		return notRunBeforeAdmission(cmd.ctx.Err(), cmd.operation)
	case <-s.life.closeSignal:
		s.life.giveBack()
		return s.life.admissionError(cmd.operation)
	}
}

// settleGrace is how long Prompt and Continue wait, after their ctx ends, for
// the Run to settle under it, when no host owns the Session's inbox.
const settleGrace = 5 * time.Second

// settled waits for the RunResult of cmd, which was admitted.
func settled(cmd sessionCommand) (RunResult, error) {
	ctx := cmd.ctx
	select {
	case response := <-cmd.result:
		return response.result, response.err
	case <-ctx.Done():
	}
	// The Run ends with ctx, since it runs under it, so wait for its settled
	// result: it carries the status that says why. A Model or Tool that
	// ignores ctx cannot hold the caller past settleGrace; the caller then
	// gets the ctx error alone, and the Run settles later.
	grace := time.NewTimer(settleGrace)
	defer grace.Stop()
	select {
	case response := <-cmd.result:
		return response.result, response.err
	case <-grace.C:
		return RunResult{}, runtimeError(codeForContext(ctx.Err()), cmd.operation, cmd.operation+" context ended", ctx.Err())
	}
}

// notRunBeforeAdmission is the error of an operation whose ctx ended before
// the Run was admitted: nothing ran and nothing was committed.
func notRunBeforeAdmission(cause error, operation string) *models.RuntimeError {
	e := runtimeError(codeForContext(cause), operation, operation+" was canceled before admission", cause)
	e.NotRun = true
	return e
}

// Transcript returns the Transcript this Session commits to.
func (s *Session) Transcript() Transcript { return s.history.transcript }

// isDurable reports whether the Session's Events are stored.
func (s *Session) isDurable() (stored bool, failure *models.RuntimeError) {
	caps, failure := s.history.capabilities()
	return caps.Durable && failure == nil, failure
}
