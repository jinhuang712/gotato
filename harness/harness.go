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
	"sync/atomic"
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
	// While Forward allows an address, it is also how often a stream asks
	// whether the writer of its Session moved: zero is once a second, and a
	// negative value is never.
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
	// Ready is called once with the Harness, before any Run, schedule or other
	// work of it starts, so that the functions of this Config can ask it. New
	// may still fail after it. Nil does nothing.
	Ready func(h *Harness)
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
	// NameWorkspace is the name of the workspace a stored Session has, for all
	// who ask, such as the real path of a folder that was opened through a link.
	// It gives a name of ResolveWorkspace back unchanged. Every read of a Session
	// asks it, so it asks no service and refuses nothing. Nil keeps what is
	// stored.
	NameWorkspace func(stored string) string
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
	office      *postoffice.Office
	admit       *admitGate
	api         http.Handler
	handlerOnce sync.Once
	handler     http.Handler
	hub         *hub
	// forwardClient reaches the other Instances.
	forwardClient *http.Client
	remoteWatch   *remoteWatchers

	ctx          context.Context
	cancel       context.CancelFunc
	streamCtx    context.Context
	streamCancel context.CancelFunc

	// ledger marks the Runs in flight here, and keeps what goes with them.
	ledger  runLedger
	watched chan struct{}

	// sessions, signIns, registered, keySeen, localDeletes and settler are apart
	// from ledger: each guards itself.
	// [CONCURRENCY] the mu of each is a leaf that never takes ledger.mu, and none of them is called with ledger.mu held. Only the lock of one Session in settler is held while ledger.mu is taken, never the other way round.

	// sessions caches the facts of the Sessions.
	sessions factsCache
	// signIns are the sign-ins of the providers.
	signIns signInBook
	// registered are the profiles as they were last registered in profiles.
	registered profileBook
	// keySeen says whether the last look found a key (keySet).
	keySeen atomic.Bool
	// localDeletes are the deletes served here whose event the watch has yet
	// to see.
	localDeletes localDeletes
	// settler remembers which Sessions were settled, and runs the settle
	// retries and the peer polling.
	settler settler

	// titles holds, by Session and call, the titles of the update_session
	// calls that have no result yet. Only the watch reads and writes it.
	titles map[string]titleCalls
	// storing lets one write at a time store what is new of a Session, so an older
	// title cannot overwrite a newer one, without blocking unrelated Sessions on
	// store I/O.
	storing keyedLocker
	// letters are the goroutines that hand the post office a letter the
	// watch found, store a title, or clean up after a deleted Session. Only the
	// watch or request cleanup adds one, and Close waits once it is over.
	letters        sync.WaitGroup
	sessionLife    keyedLocker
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
	orch orchState
	// reports are those of background helpers on their way to their parents.
	reports reports

	// pauses holds which Runs are paused, and by whom.
	pauses pauses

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
	h.keySeen.Store(cfg.NewModel != nil || setup.KeySet)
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
	if h.forwards() {
		h.remoteWatch = newRemoteWatchers(h.ctx, h.streamPollInterval(), h.remoteWriterAddress)
	}
	if cfg.Ready != nil {
		cfg.Ready(h)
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
		sessions:     newFactsCache(),
		ledger:       newRunLedger(),
		registered:   newProfileBook(),
		signIns:      newSignInBook(),
		localDeletes: newLocalDeletes(),
		settler:      newSettler(),
		watched:      make(chan struct{}),
		shutdown:     make(chan struct{}),
		peers:        peers{streams: map[*openStream]struct{}{}},
		orch:         newOrchState(),
		reports:      newReports(),
		pauses:       newPauses(),
	}
	if err := h.admit.validate(); err != nil {
		return nil, err
	}
	if h.attachments == nil {
		h.attachments = newLocalAttachmentStore(cfg.FilesDir, cfg.DescribeFile)
	}
	if h.forwards() {
		h.forwardClient = newForwardClient(cfg.Forward.Client)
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
		h.settler.runBackground(h.lookAround)
	}
	if h.cfg.SweepScratch != nil {
		h.settler.runBackground(func() { h.sweepScratch(h.ctx) })
	}
	// [DATA-LOSS] while another Daemon runs, a schedule that is overdue waits for a slot there and was not missed.
	if h.cfg.Peers == nil || !h.askPeers(h.ctx, nil).any {
		h.orch.sched.settleMissed()
	}
	h.orch.sched.start()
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
	if pinned := h.pinnedRunWorkspace(string(session)); pinned != "" {
		return pinned, nil
	}
	f, err := h.facts(context.Background(), string(session))
	if err != nil {
		return "", err
	}
	return f.workspace, nil
}
