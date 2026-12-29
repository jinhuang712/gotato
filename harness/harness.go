// Package harness is the service a Daemon serves: it composes the runtime's
// Runner over a local or injected Store, mounts the runtime's HTTP contract,
// and adds the routes of the Daemon (contract.Route...), so that a Run started
// by a Client goes on after the Client closes.
package harness

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/internal/keylock"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// defaultInstance is the label of the Runner's Instance when Config gives none.
const defaultInstance = "harness"

// Harness is the service of a Daemon.
type Harness struct {
	// cfg is what the Harness was given, with the defaults and the store that
	// was opened in the places left empty.
	cfg Config
	// shared is whether other remote Instances may use the store too.
	shared bool
	models Models
	// contexts builds the Context of every Agent.
	contexts core.ContextBuilder
	started  time.Time
	profiles *profile.Registry
	runner   *host.Runner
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

	watched chan struct{}

	// sessions, signIns, registered, told, localDeletes and settler are apart:
	// each guards itself.
	// [CONCURRENCY] the mu of each is a leaf that takes no other. Only the lock of one Session in settler is held while sessionBook.mu is taken, never the other way round.

	// sessions is what is kept here of each Session: its facts and its Runs.
	sessions sessionBook
	// signIns are the sign-ins of the providers.
	signIns signInBook
	// registered are the profiles as they were last registered in profiles.
	registered profileBook
	// told is what the Clients know of the person's models (seeCatalog).
	told toldCatalog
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
	storing keylock.Locks
	// letters are the goroutines that hand the post office a letter the
	// watch found, store a title, or clean up after a deleted Session. Only the
	// watch or request cleanup adds one, and Close waits once it is over.
	letters        sync.WaitGroup
	sessionLife    keylock.Locks
	fileSweeper    coalescer
	scratchSweeper coalescer

	// worked is what the stored Sessions say of the person's work.
	worked workRead
	// helped is what the stored Sessions of helpers say they used.
	helped helperRead
	// found is what searches read of the Sessions.
	found searchCache

	// peers are the other Daemons on the same Sessions.
	peers peers

	// slots are those of the Sessions that run for a spawn or a schedule.
	slots spawnSlots
	// waits are what Sessions wait for of each other.
	waits *sendWaits
	// sched runs the schedules.
	sched *scheduler
	// work is what goes on beside the requests, such as the wait for a helper, and
	// ends with ctx. Close waits for it.
	work sync.WaitGroup
	// reports are those of background helpers on their way to their parents.
	reports reports
	// labels are those of the files that messages carry.
	labels fileLabels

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
	h.told.takes(setup.Catalog)
	if h.cfg.Store, err = cfg.openStore(); err != nil {
		return nil, err
	}
	agent, err := h.ensureProfile(setup.DefaultModel, setup.DefaultEffort)
	if err != nil {
		return nil, err
	}
	if err := h.startRunner(agent); err != nil {
		return nil, err
	}
	h.hub = newHub(cfg.Tasks)
	h.sched = newScheduler(h)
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
	shared := cfg.sharesStore()
	cfg = cfg.withDefaults()
	h := &Harness{
		cfg:          cfg,
		shared:       shared,
		models:       cfg.Models,
		contexts:     cfg.Registry.ContextBuilder(),
		admit:        newAdmitGate(cfg.Admitter),
		started:      time.Now(),
		profiles:     profile.NewRegistry(nil),
		sessions:     newSessionBook(),
		registered:   newProfileBook(),
		signIns:      newSignInBook(),
		localDeletes: newLocalDeletes(),
		watched:      make(chan struct{}),
		shutdown:     make(chan struct{}),
		peers:        peers{streams: map[*openStream]struct{}{}},
		waits:        newSendWaits(),
		reports:      newReports(),
		labels:       newFileLabels(),
		pauses:       newPauses(),
	}
	if err := h.admit.validate(); err != nil {
		return nil, err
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

// startBackground starts what goes on beside the requests: the look at the other
// Daemons, the schedules, and the sweep and the reports a last Daemon left.
func (h *Harness) startBackground() {
	if h.cfg.Peers != nil {
		h.settler.background.Go(h.lookAround)
	}
	if h.cfg.SweepScratch != nil {
		h.settler.background.Go(func() { h.sweepScratch(h.ctx) })
	}
	// [DATA-LOSS] while another Daemon runs, a schedule that is overdue waits for a slot there and was not missed.
	if h.cfg.Peers == nil || len(h.askPeers(h.ctx, nil, nil, nil).daemons) == 0 {
		h.sched.settleMissed()
	}
	h.sched.start()
	h.work.Go(func() { h.reconcilePendingNotifies("") })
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
		Store:        h.cfg.Store,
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

// instanceName is the Harness's configured Runner Instance label prefix.
func (h *Harness) instanceName() string { return cmp.Or(h.cfg.Instance, defaultInstance) }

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
