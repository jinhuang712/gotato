// Package harness is the service a Daemon serves: it composes the runtime's
// Runner over a local or injected Store, mounts the runtime's HTTP contract,
// and adds the routes of the Daemon (contract.Route...), so that a Run started
// by a Client goes on after the Client closes.
package harness

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// Config is what a Harness is built from.
type Config struct {
	// Store keeps the Sessions' Records and the Instances' Liveness rows.
	// When Store.Records is set, Harness uses Store directly instead of
	// opening a FileStore or MemoryStore from DataDir; Store.Liveness may be
	// a separate adapter, or nil when Store.Records also implements
	// store.Liveness.
	Store store.Store
	// DataDir holds the Sessions, in <DataDir>/sessions, when Store.Records
	// is nil. Empty keeps them in memory.
	DataDir string
	// GlobalDir is the person's configuration directory, reported in Status.
	GlobalDir string
	// Version is the Daemon's version, reported in Status.
	Version string
	// Address is the HTTP endpoint other Instances use to reach this Harness
	// (such as "http://10.0.0.7:8080"), advertised in Liveness.
	Address string
	// Forward configures HTTP forwarding to another live Instance's advertised
	// Address (from Liveness) when a request reaches an Instance that is not
	// currently writing the Session. Nil disables HTTP forwarding; local
	// Unix-socket peers (Peers) are unaffected.
	Forward *ForwardConfig
	// Bounds guards this Instance's in-memory Sessions and busy policy.
	// When Queue is empty, host.QueuePolicyWait is used.
	Bounds host.Bounds
	// Warm sets how long idle Sessions stay in memory and whether they
	// compact while idle. Zero uses the runtime's default.
	Warm host.WarmPolicy
	// Heartbeat configures how this Instance renews its Liveness row.
	// Zero uses the runtime's default.
	Heartbeat host.Heartbeat
	// DrainTimeout bounds how long Drain waits for Runs in flight.
	// Zero uses the runtime's default.
	DrainTimeout time.Duration
	// StreamPoll sets how often an idle Session stream polls the Store for
	// Events written by another Instance. Zero uses the runtime's default.
	StreamPoll time.Duration
	// Admitter optionally gates every Harness-managed Run admission before
	// Harness transfers its pins (evaluated outside the Runner's internal table
	// lock). Nil allows all Runs.
	Admitter host.Admitter
	// Models are the models a Run can use and the person's choices of them.
	// Nil is none, and then NewModel builds every model.
	Models Models
	// NewModel builds the model of a model ID and an effort. Nil builds it
	// with Models.
	NewModel func(model, effort string) (models.Model, error)
	// Tools are the native tools of every Agent: every request declares them.
	Tools []models.Tool
	// InternalTools are Gotato's own tools beside the native ones. The model
	// runs them with call, from the definitions a notice gives it.
	InternalTools []models.Tool
	// SessionTools returns what one Session runs with call beside them: its
	// skills. The model is told of them in the Session's workspace context. Nil
	// is none.
	SessionTools func(session models.SessionID) []models.Tool
	// ModelTools returns the tools an Agent on a model of facts has besides
	// Tools, such as one that shows it images. Nil is none.
	ModelTools func(facts models.ModelFacts) []models.Tool
	// ContextBuilder builds the Context. Nil is the runtime's default.
	ContextBuilder core.ContextBuilder
	// Pin is called before a Run starts. Its release runs when the admission
	// ends, after any follow-on Runs, or when admission fails.
	Pin func(session models.SessionID, workspace string) (release func(), err error)
	// Versions are the rules and skills of the Run a Session is pinned for.
	// Nil tells no model of a change to them.
	Versions func(session models.SessionID) Versions
	// MatchPathRules returns the active path-scoped atomic rules from the
	// Session's pinned snapshot matching targetPath. Nil disables path-scoped
	// rule activation.
	MatchPathRules func(session models.SessionID, targetPath string) []rules.Rule
	// Describe fills the rules, skills and problems of a Catalog for a
	// workspace. Nil is none.
	Describe func(workspace string) (rules []contract.RuleInfo, skills []contract.SkillInfo, problems []string)
	// Attachments persists and describes files carried by messages. When nil,
	// Harness uses a local-disk store over FilesDir and DescribeFile.
	Attachments AttachmentStore
	// FilesDir holds the files that messages carried, in a folder for each
	// Session, when Attachments is nil. Empty refuses uploaded file bytes.
	FilesDir string
	// DescribeFile says in a few words what the file at a path is, such as its
	// format and size, when Attachments is nil. Nil calls each a file.
	DescribeFile func(path string) string
	// Tasks are the background tasks. Nil is none.
	Tasks TaskSource
	// Workspaces are the named Workspaces. Nil is none, and none can be made.
	Workspaces Workspaces
	// Rules manages Gotato-specific atomic rule files. Nil disables rule routes.
	Rules RulesService
	// Proposals manages queued rule proposals from ToolRemember. Nil disables remember proposals.
	Proposals ProposalService
	// Experimental manages optional experimental feature toggles. Nil treats all flags as disabled.
	Experimental ExperimentalService
	// ResolveWorkspace resolves and validates the workspace named when a
	// Session is created or forked. Nil accepts any workspace string as-is
	// (including empty or logical identifiers) without touching the local
	// filesystem.
	ResolveWorkspace func(asked string) (string, error)
	// Search handles GET RouteSearch when set (for example, backed by a
	// database full-text index). Nil falls back to scanning the newest
	// Sessions in memory.
	Search func(ctx context.Context, q contract.SearchQuery) (contract.SearchResult, error)
	// ToolProvider gives every Agent the tools of external servers. That of MCP
	// servers, harness/cmd/mcp, brings the routes that manage them too. Nil is
	// none. Close leaves it open.
	ToolProvider ToolProvider
	// Forget is called once a Session is deleted, so that the services drop
	// what they keep for it. Nil does nothing.
	Forget func(session models.SessionID)
	// SweepScratch removes orphan Scratchpads of deleted Sessions and stale
	// Scratchpads untouched longer than maxAge. Nil does nothing.
	SweepScratch func(existing func() (keep, active map[string]bool, err error), maxAge time.Duration) error
	// Socket is the Daemon's socket, reported in Status.
	Socket string
	// Instance is the Runner's Instance label prefix. Empty uses "harness".
	Instance string
	// Peers lists the sockets of the other Daemons that may serve the same
	// DataDir, such as the one an upgrade left at work. Nil is none.
	Peers func() []string
}

// TaskSource is where the background tasks of the Agents live.
type TaskSource interface {
	// Tasks lists every task, newest first.
	Tasks() []contract.TaskInfo
	// StopTask stops a task, or fails when there is none of that ID.
	StopTask(id string) error
	// TaskOutput reads what a task wrote, as contract.RouteTaskOutput says, or
	// fails with not_found when there is none of that ID.
	TaskOutput(ctx context.Context, id string, from int64, limit int) (contract.TaskOutput, error)
	// Running counts the tasks still running.
	Running() int
}

// instanceName is the default label of the Runner's Instance.
const instanceName = "harness"

// scratchMaxAge is how long an untouched Scratchpad stays on disk before
// sweeping removes it.
const scratchMaxAge = 30 * 24 * time.Hour

// Harness is the service of a Daemon.
type Harness struct {
	cfg         Config
	models      Models
	attachments AttachmentStore
	started     time.Time
	store       store.Store
	profiles    *profile.Registry
	runner      *host.Runner
	// office hands the harness's notices to the Runner.
	office           *postoffice.Office
	admit            *admitGate
	api              http.Handler
	handlerOnce      sync.Once
	handler          http.Handler
	hub              *hub
	forwardTransport *http.Transport
	remoteWatch      *remoteWatchers

	ctx          context.Context
	cancel       context.CancelFunc
	streamCtx    context.Context
	streamCancel context.CancelFunc

	mu       sync.Mutex
	sessions map[string]*facts
	// running holds each Session with a Run in flight here, with the ID of
	// that Run: empty while a Run the Harness launched has not started.
	// admissions tracks ownership of an admitted Run and any follow-on Runs
	// until the Runner releases the admission.
	// lastEnded is the ID of the last Run of each Session that ended, made
	// at the first.
	running    map[string]models.RunID
	admissions map[string]*runAdmission
	lastEnded  map[string]models.RunID
	// stops holds the letter of each Session's last Run that was stopped or
	// gone back past, made at the first.
	stops map[string]stopLetter
	// closed holds the Segments of each Session that closed with no Run in
	// flight, for the letters of its next Run, made at the first.
	closed     map[string][]core.Segment
	ended      map[string]chan struct{}
	registered map[string]registeredProfile
	mcpPins    map[string]*mcpRunPin
	keySeen    bool
	draining   bool
	// signIns holds the last sign-in of each provider, signInSeq the number
	// of the newest, so an older one that ends later changes nothing, and
	// signInDone the number of the last that ended.
	signIns    map[string]contract.SignIn
	signInSeq  map[string]int
	signInDone map[string]int
	runs       sync.WaitGroup
	watched    chan struct{}
	// titles holds, by Session and call, the titles of the update_session
	// calls that have no result yet. Only the watch reads and writes it.
	titles map[string]titleCalls
	// titleLocks serializes per-Session reading and persisting of pending
	// titles so an older report cannot overwrite a newer title without blocking
	// unrelated Sessions on store I/O.
	titleLocks keyedLocker
	// letters are the goroutines that hand the post office a letter the
	// watch found, store a title, or clean up after a deleted Session. Only the
	// watch or request cleanup adds one, and Close waits once it is over.
	letters        sync.WaitGroup
	sessionLife    keyedLocker
	scopeBusy      map[string]chan struct{}
	deletedLocal   map[string]localDelete
	fileSweeper    coalescer
	scratchSweeper coalescer

	// work is what the stored Sessions say of the person's work.
	work workRead
	// helped is what the stored Sessions of helpers say they used.
	helped helperRead
	// found is what searches read of the Sessions.
	found searchCache

	// peers are the other Daemons on the same Sessions.
	peers peers

	// orch holds multi-agent orchestration state and the local scheduler.
	orch  orchState
	clock func() time.Time

	// pauses holds which Runs are paused, and by whom.
	pauses pauses

	// settleLocks serializes per-Session settlement I/O; settleMu guards only
	// the in-memory settled and waiting maps; settles tracks background settle
	// retries and peer polling.
	settleLocks keyedLocker
	settleMu    sync.Mutex
	settled     map[string]bool
	waiting     map[string]bool
	settles     sync.WaitGroup

	shutdownOnce sync.Once
	shutdown     chan struct{}
	closeOnce    sync.Once
	closeErr     error
}

// New builds a Harness and starts its Runner.
func New(cfg Config) (*Harness, error) {
	h, err := newHarness(cfg)
	if err != nil {
		return nil, err
	}
	setup := h.setup()
	h.keySeen = cfg.NewModel != nil || setup.KeySet
	if err := h.openStore(); err != nil {
		return nil, err
	}
	agent, err := h.ensureProfile(setup.Default.Model, setup.Default.Effort)
	if err != nil {
		return nil, err
	}
	if err := h.startRunner(agent); err != nil {
		return nil, err
	}
	h.hub = newHub(cfg.Tasks)
	h.orch.sched = newScheduler(h)
	h.ctx, h.cancel = context.WithCancel(context.Background())
	h.streamCtx, h.streamCancel = context.WithCancel(h.ctx)
	if h.canForwardAny() {
		h.remoteWatch = newRemoteWatchers(h.ctx, h.streamPollInterval(), h.remoteWriterAddressStatus)
	}
	if err := h.watch(); err != nil {
		h.cancel()
		return nil, errors.Join(err, h.runner.Close(context.Background()))
	}
	h.startBackground()
	return h, nil
}

// newHarness initializes a Harness struct and fills default adapters.
func newHarness(cfg Config) (*Harness, error) {
	h := &Harness{
		cfg:          cfg,
		models:       cfg.Models,
		attachments:  cfg.Attachments,
		admit:        newAdmitGate(cfg.Admitter),
		started:      time.Now(),
		profiles:     profile.NewRegistry(nil),
		sessions:     map[string]*facts{},
		running:      map[string]models.RunID{},
		admissions:   map[string]*runAdmission{},
		ended:        map[string]chan struct{}{},
		registered:   map[string]registeredProfile{},
		mcpPins:      map[string]*mcpRunPin{},
		signIns:      map[string]contract.SignIn{},
		signInSeq:    map[string]int{},
		signInDone:   map[string]int{},
		deletedLocal: map[string]localDelete{},
		settled:      map[string]bool{},
		waiting:      map[string]bool{},
		watched:      make(chan struct{}),
		shutdown:     make(chan struct{}),
		peers:        peers{streams: map[*openStream]struct{}{}},
		orch:         newOrchState(),
		pauses:       newPauses(),
	}
	if err := h.admit.validate(); err != nil {
		return nil, err
	}
	if h.attachments == nil {
		h.attachments = &localAttachmentStore{dir: cfg.FilesDir, describe: cfg.DescribeFile}
	}
	if cfg.Forward != nil && cfg.Forward.Allow != nil && cfg.Forward.Client == nil {
		h.forwardTransport = newForwardTransport()
	}
	if h.models == nil {
		// [CONTRACT] a model is built by NewModel or by Models; with neither a Run has none.
		if cfg.NewModel == nil {
			return nil, errors.New("harness: neither Models nor NewModel is given")
		}
		h.models = factoryModels{}
	}
	return h, nil
}

// startBackground starts the Harness's background housekeeping tasks.
func (h *Harness) startBackground() {
	if h.cfg.Peers != nil {
		h.settles.Go(h.lookAround)
	}
	if h.cfg.SweepScratch != nil {
		h.settles.Go(func() { h.sweepScratch(h.ctx) })
	}
	if h.orch.sched != nil {
		h.orch.sched.start()
	}
	h.orch.wg.Go(func() { h.reconcilePendingNotifies("") })
}

// startRunner starts the Runner on the store, with agent as the profile of a
// Run that names none, and builds what is given the Runner: the Office that
// hands it the harness's notices, and the routes of the runtime's HTTP API.
func (h *Harness) startRunner(agent string) error {
	bounds := h.cfg.Bounds
	if bounds.Queue == "" {
		// A Prompt sent as the last Run releases its Session waits for it.
		bounds.Queue = host.QueuePolicyWait
	}
	runner, err := host.New(host.Config{
		Store:        h.store,
		Profiles:     h.profiles,
		DefaultAgent: agent,
		Instance:     h.instanceName(),
		Address:      h.cfg.Address,
		Bounds:       bounds,
		Warm:         h.cfg.Warm,
		Heartbeat:    h.cfg.Heartbeat,
		DrainTimeout: h.cfg.DrainTimeout,
		StreamPoll:   h.cfg.StreamPoll,
		Admitter:     runAdmitter{},
	})
	if err != nil {
		return fmt.Errorf("harness: start the runner: %w", err)
	}
	h.runner = runner
	h.office = postoffice.New(runner.Notice)
	var apiOpts []httpapi.Option
	if h.cfg.Forward != nil && h.cfg.Forward.Allow != nil {
		apiOpts = append(apiOpts, httpapi.WithForwarding(h.cfg.Forward.Client, h.cfg.Forward.Allow))
	}
	h.api = httpapi.New(runner, apiOpts...)
	return nil
}

// openStore opens the store of the Sessions.
func (h *Harness) openStore() error {
	if h.cfg.Store.Records != nil {
		liveness := h.cfg.Store.Liveness
		if liveness == nil {
			liveness, _ = h.cfg.Store.Records.(store.Liveness)
		}
		if liveness == nil {
			return errors.New("harness: Store.Liveness is nil")
		}
		h.store = store.Store{Records: h.cfg.Store.Records, Liveness: liveness}
		return nil
	}
	if h.cfg.DataDir == "" {
		mem := store.NewMemoryStore()
		h.store = store.Store{Records: mem, Liveness: mem}
		return nil
	}
	files, err := store.NewFileStore(filepath.Join(h.cfg.DataDir, "sessions"))
	if err != nil {
		return fmt.Errorf("harness: open the store: %w", err)
	}
	h.store = store.Store{Records: files, Liveness: files}
	return nil
}

// instanceName is the Harness's configured Runner Instance label prefix.
func (h *Harness) instanceName() string { return orDefault(h.cfg.Instance, instanceName) }

// multiInstance reports whether this Harness may share its Store with other
// remote Instances (injected Store, advertised Address, or HTTP Forwarding).
func (h *Harness) multiInstance() bool {
	return h.cfg.Store.Records != nil || h.cfg.Address != "" || h.cfg.Forward != nil
}

// orDefault is value, or fallback when value is empty.
func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// Runner is the runtime's Runner the Harness composes.
func (h *Harness) Runner() *host.Runner { return h.runner }

// Shutdown is closed once a Client asks the Daemon to end (RouteShutdown).
func (h *Harness) Shutdown() <-chan struct{} { return h.shutdown }

// Leases counts what keeps the Daemon alive: Clients on RouteEvents, Runs in
// flight, and background tasks running.
func (h *Harness) Leases() contract.Leases {
	h.mu.Lock()
	runs := max(len(h.running), len(h.admissions))
	h.mu.Unlock()
	leases := contract.Leases{
		Clients:   h.hub.count(),
		Runs:      max(runs, h.runner.ActiveRuns()),
		Schedules: h.activeSchedules(),
	}
	if h.cfg.Tasks != nil {
		leases.Tasks = h.cfg.Tasks.Running()
	}
	return leases
}

// TitleByPerson reports whether the person gave a Session's title, so the
// Agent's reported title is not shown. A Session it cannot read reports false.
func (h *Harness) TitleByPerson(session models.SessionID) bool {
	f, err := h.facts(context.Background(), string(session))
	return err == nil && f.byPerson
}

// Workspace is the directory a Session's tools work in. While a Run admission
// is active, it returns the scope locked at admission so tools and registry
// snapshots always see the same workspace.
func (h *Harness) Workspace(session models.SessionID) (string, error) {
	if pinned, ok := h.pinnedRunWorkspace(string(session)); ok {
		return pinned, nil
	}
	f, err := h.facts(context.Background(), string(session))
	if err != nil {
		return "", err
	}
	return f.workspace, nil
}

// Drain admits no new Run, ends the event streams, and waits for the Runs in
// flight, which the Runner stops once its drain timeout passes.
func (h *Harness) Drain(ctx context.Context) error {
	h.beginDrain()
	return errors.Join(h.runner.Drain(ctx), h.waitRuns(ctx))
}

func (h *Harness) beginDrain() {
	h.mu.Lock()
	h.draining = true
	h.mu.Unlock()
	if h.orch.sched != nil {
		h.orch.sched.poke()
	}
	h.streamCancel()
	h.hub.close()
}

// Close stops every Run left (including follow-on Runs), the watch of the
// Sessions, and the Runner. A second Close returns what the first did.
func (h *Harness) Close(ctx context.Context) error {
	h.closeOnce.Do(func() {
		h.beginDrain()
		h.cancel()
		drainDone := h.stopRunnerRuns()
		<-h.watched
		h.letters.Wait()
		h.settles.Wait()
		waitErr := h.waitRuns(ctx)
		h.orch.wg.Wait()
		if waitErr == nil {
			select {
			case <-drainDone:
			case <-ctx.Done():
			}
		}
		h.closeErr = errors.Join(waitErr, h.runner.Close(ctx), h.storeTitlesLeft(ctx))
		if h.forwardTransport != nil {
			h.forwardTransport.CloseIdleConnections()
		}
	})
	return h.closeErr
}

// stopRunnerRuns invokes Runner.Drain with an already-canceled context so any
// follow-on Runs (whose contexts detached from h.ctx) are stopped immediately
// via their handles without blocking Close past its own context deadline.
func (h *Harness) stopRunnerRuns() <-chan struct{} {
	stopCtx, cancelStop := context.WithCancel(context.Background())
	cancelStop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = h.runner.Drain(stopCtx)
	}()
	return done
}

// waitRuns waits for the goroutines of the Runs, or for ctx.
func (h *Harness) waitRuns(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		h.runs.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		// [LIVENESS] a Run that ignores its stop cannot hold the Harness past ctx.
		return fmt.Errorf("harness: wait for the runs: %w", ctx.Err())
	}
}

// isDraining reports whether Drain was called.
func (h *Harness) isDraining() bool {
	h.mu.Lock()
	draining := h.draining
	h.mu.Unlock()
	return draining || h.runner.Draining()
}
