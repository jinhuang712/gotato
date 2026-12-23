// Package host hosts many Sessions on many instances: AgentProfiles registered
// by name (package profile), a Store of Session Records (package store), and a
// live Session built for each Run, with the Claims, the heartbeat, the warm
// copies, the drain and the admission that keep any instance able to serve any
// Session.
//
// Session semantics stay in the runtime. For every Run the Runner loads the
// Session's Record, takes the Session's lock, looks up the Session's
// AgentProfile by name, builds a live core.Session from it exactly as an
// application would (WithTranscript,
// WithContextBuilder, WithToolSource, WithFeed,
// compaction.AutoCompact), runs it, closes it, and saves the Record.
// Continuity lives in the Store, so any process holding the Store can serve
// any Session.
//
// After a Run the Session stays in memory as a warm copy (Config.Warm,
// WarmPolicy): a cache, never a lock. It holds no Claim while it idles, the
// next Run uses it only while the Store's head is still the copy's, and it
// is compacted by its own timer before its prompt cache expires, then leaves
// at its TTL. Warm Sessions count toward Admission.MaxActiveSessions: at
// the limit a new Run evicts the longest-idle one first. Admission.MaxWarmSessions
// bounds the warm ones alone (10000 unless set), by the same eviction.
//
//	profiles := profile.NewRegistry(nil)
//	_ = profiles.RegisterAgentProfileInline(profile.AgentProfile{Name: "default", Model: model, Tools: tools})
//	runner, _ := host.New(host.Config{
//	    Store:        st,
//	    Profiles:     profiles,
//	    DefaultAgent: "default",
//	})
//	result, _ := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "hello"})
//
// Package adapters/http exposes a Runner over HTTP; the gotato CLI drives one
// in-process. Both are thin.
package host

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/host/internal/clock"
	"github.com/jinhuang712/gotato/runtime/host/internal/heartbeat"
	"github.com/jinhuang712/gotato/runtime/host/internal/runs"
	"github.com/jinhuang712/gotato/runtime/host/internal/warm"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// persistContext returns a context for a write that must happen even when ctx
// is canceled: it keeps ctx's values, drops its cancellation, and ends after
// the bound of a store write (writeTimeout), so a stalled Store cannot pin a settled Run. It bounds
// the terminal Session write and the cleanup delete, as the Writer bounds each
// of its own writes.
func persistContext(ctx context.Context) (context.Context, context.CancelFunc) {
	// [DATA-LOSS] the terminal write of a canceled Run still happens, and a stalled Store cannot hold it for good.
	return context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
}

// ReservedPrefix starts every Session metadata key the Runner owns. A caller
// that sets a key with this prefix (CreateSession, RunRequest.Metadata,
// RunRequest.Update, or the HTTP API) is refused with ErrReservedKey before
// anything is written: nothing under it is a setting a client may choose. The
// AgentProfile changes only by RunRequest.Agent, a Tool is switched only by
// SetToolActive, and the prompt cache key only by Fork.
const ReservedPrefix = "gotato."

// The Session metadata keys the Runner writes and reads, all under
// ReservedPrefix. A client reads them from a Record's metadata; none can set one.
const (
	metaAgent    = ReservedPrefix + "agent"     // AgentProfile name used for this Session
	metaTask     = ReservedPrefix + "task_spec" // the TaskSpec a Session was opened for, as the Run found it (encodeTaskSpec)
	metaModel    = ReservedPrefix + "model"     // informational: model name last used
	metaCacheKey = ReservedPrefix + "cache_key" // the prompt cache key; a fork keeps its parent's
	// metaToolPrefix + <tool id> = "inactive" hides one of the Agent's Tools
	// from the Model for this Session. Tool activation is Session state.
	metaToolPrefix = ReservedPrefix + "tool."
)

// ToolEntry describes one Tool of an Agent as seen by a Session.
//
// A Tool of a ToolSet carries the ToolSet's name; Active says whether the
// Session switched it off. A ToolSet that failed its last resolution is one
// entry with the ToolSet's name as Spec.ID and Unavailable set.
type ToolEntry struct {
	Spec        models.ToolSpec `json:"spec"`
	Active      bool            `json:"active"`
	ToolSet     string          `json:"toolset,omitempty"`
	Unavailable bool            `json:"unavailable,omitempty"`
}

// Runner serves Runs against Sessions. It is built from parts that each do one
// job, with a lock of their own, and calls them in order (decision 048): the
// Liveness row, the table of admitted Runs, the warm copies, the Session locks,
// the Feeds, the Session streams and the releases that failed. The Runner holds
// the definitions and the store, one clock and the test hooks.
type Runner struct {
	// instance is this Runner's Liveness row: its name, the row and the guard
	// (heartbeat.go).
	instance *heartbeat.Row
	// runs holds the admitted Runs, their counts and the drain wait
	// (internal/runs). Lock order: runs, then warm.
	runs *runs.Table[*runHandle, *warmCopy]
	// warm holds the idle Sessions, each a cache of a Record and never a lock
	// (warm.go).
	warm *warm.Cache[*warmCopy]
	// recaps holds the Recaps under way, which outlive a canceled compaction.
	recaps recaps
	// locks serializes the Runs of a Session in this process (locks.go).
	locks *sessionLocks
	// feeds are the Instance's stream and the Feeds of the Records in use
	// (events.go).
	feeds *feedSet
	// streams are the Session streams open for clients (streams.go).
	streams streamSet
	// releases holds the Sessions whose release write failed (release.go).
	releases releaseSet

	// profiles are the definitions the Runner serves, and defaultAgent is the
	// AgentProfile a request that names none runs.
	profiles     *profile.Registry
	defaultAgent string
	store        store.Store

	// The settings of the Runner (Config): what the Liveness row and the wait
	// for another Instance's Session take, the bounds that guard the Instance,
	// the Admitter, and the bounds on the waits of ToolSets and of a drain
	// (negative is none).
	heartbeat      Heartbeat
	warmPolicy     WarmPolicy
	timeAway       time.Duration
	bounds         Bounds
	admitter       Admitter
	toolSetTimeout time.Duration
	drainTimeout   time.Duration

	// pauseMu serializes PauseSession and ResumeSession against Close setting
	// closed, so neither can slip past stopPaused once Close has begun.
	// Lock order: h.liveMu, h.mu, pauseMu, asks.mu, live.run.mu.
	pauseMu sync.RWMutex
	// asks holds the pauses that wait for a Run to begin (pauseask.go).
	asks pauseAsks
	// closed says Close was called: no Run is paused or resumed from then on.
	closed atomic.Bool

	// clock is the one clock of the Runner: every time it reads or waits for.
	clock clock.Clock
	// hooks are what the tests of this package set (export_test.go).
	hooks testHooks
}

// testHooks are the hooks the tests of this package set, and nothing else
// does: each is nil, or zero, in a Runner that runs for real.
type testHooks struct {
	// beforeDetach runs when a Run has settled and its live Session still
	// takes messages.
	beforeDetach func()
	// beforePause runs when PauseSession or ResumeSession is about to change a
	// pause, and has seen that the Runner is open.
	beforePause func()
	// closing runs when Close has closed the Runner, and has not looked for paused
	// Runs yet.
	closing func()
	// onSendRetry runs each time Send goes round its loop again.
	onSendRetry func()
	// beforeRelease runs when a Run no longer takes messages and still holds
	// the Session.
	beforeRelease func()
	// drainStop is how long Drain waits for the Runs it stopped:
	// drainStopWait when zero.
	drainStop time.Duration
}

// call calls f, when there is one: a test hook, or a callback a caller may leave
// out.
func call(f func()) {
	if f != nil {
		f()
	}
}

// New validates the configuration and creates a Runner.
func New(cfg Config) (*Runner, error) {
	if err := checkRequired(cfg); err != nil {
		return nil, err
	}
	r := &Runner{
		store:          cfg.Store,
		heartbeat:      cfg.Heartbeat.withDefaults(),
		streams:        streamSet{poll: cfg.StreamPoll},
		feeds:          newFeedSet(cfg.Store.Records),
		toolSetTimeout: cfg.ToolSetTimeout,
		drainTimeout:   cfg.DrainTimeout,
		profiles:       cfg.Profiles,
		defaultAgent:   cfg.DefaultAgent,
		warmPolicy:     cfg.Warm,
		timeAway:       cfg.TimeAwayAfter,
		bounds:         cfg.Bounds,
		admitter:       cfg.Admitter,
		runs:           runs.New[*runHandle, *warmCopy](),
		locks:          newSessionLocks(),
		clock:          cfg.clock,
	}
	if r.clock == nil {
		r.clock = clock.System()
	}
	r.instance = heartbeat.New(heartbeat.Config{
		Store:    cfg.Store.Liveness,
		Clock:    r.clock,
		Label:    strings.TrimSpace(cfg.Instance),
		Address:  strings.TrimSpace(cfg.Address),
		TTL:      r.heartbeat.TTL,
		OnLapse:  r.lapseNotice,
		OnRename: func() { r.dropAllWarm(core.UnloadWhyLivenessLapsed) },
		OnBeat:   r.repairReleases,
	})
	if err := r.applyDefaults(); err != nil {
		return nil, err
	}
	r.warm = warm.New[*warmCopy](r.clock)
	return r, nil
}

// Instance returns the name this Runner writes its Claims with: Config.Instance
// and a random suffix, or a generated name when none was set. It is new for
// each start, and new again when the Runner took a new name after its Liveness
// row expired (see Lapsed).
func (r *Runner) Instance() string { return r.id() }

// Record reads a Session's whole Record from the store, as a Document: its
// facts, Runs, usage and Events. It is a copy and changes nothing: a Set on what
// it returns would be stored nowhere, so it has none.
func (r *Runner) Record(ctx context.Context, sessionID string) (record.Document, error) {
	rec, err := store.View(ctx, r.store.Records, sessionID)
	if err != nil {
		return record.Document{}, storeFailureOf(ctx, err)
	}
	return rec.Snapshot(), nil
}

// Events reads a Session's stored Events from the store: every Entry of its
// Record that is an Event, in the order of their numbers, as typed Events.
func (r *Runner) Events(ctx context.Context, sessionID string) ([]core.Event, error) {
	events, err := store.StoredEvents(ctx, r.store.Records, sessionID, 0, 0)
	return events, storeFailureOf(ctx, err)
}

// Sessions lists the stored Sessions, the most recently updated first, a page
// at a time: the first for a zero ListQuery, and the next for the Cursor a page
// names as its Next. A page may repeat or skip a Session updated while a caller
// pages. It needs a store whose Records is a store.Lister; without one it is
// not_supported.
func (r *Runner) Sessions(ctx context.Context, q store.ListQuery) (store.ListPage, error) {
	lister, ok := r.store.Records.(store.Lister)
	if !ok {
		return store.ListPage{}, models.ErrorOf(models.CodeNotSupported, "host: the store does not list Sessions (its Records is not a store.Lister)")
	}
	page, err := lister.List(ctx, q)
	return page, storeFailureOf(ctx, err)
}

// AgentProfiles lists the registered AgentProfile names, sorted.
func (r *Runner) AgentProfiles() []string { return r.profiles.AgentProfiles() }

// AgentProfile returns one registered AgentProfile, as a Session built now would
// run it; an empty name means the default (Config.DefaultAgent). A name nothing
// is registered under is ErrUnknownAgent.
func (r *Runner) AgentProfile(ctx context.Context, name string) (profile.AgentProfile, error) {
	return r.agentNamed(ctx, name)
}

// TaskInfo is one registered TaskSpec as Tasks lists it.
type TaskInfo struct {
	// Name is the name the TaskSpec is registered under.
	Name string `json:"name"`
	// Agent is the name of the AgentProfile the TaskSpec runs. It is empty when
	// the TaskSpec could not be read now (its store failed, its row is gone or
	// invalid): the name is still listed, since it is registered.
	Agent string `json:"agent,omitempty"`
}

// Tasks lists the registered TaskSpecs, sorted by name, each with the
// AgentProfile it runs. A TaskSpec registered from a store is read for its
// profile; one that cannot be read is listed without it rather than failing the
// whole list, so one bad row does not hide the others. Opening a Session for
// it reports the cause (CreateSessionRequest.Task, RunRequest.Task).
func (r *Runner) Tasks(ctx context.Context) []TaskInfo {
	names := r.profiles.TaskSpecs()
	tasks := make([]TaskInfo, 0, len(names))
	for _, name := range names {
		info := TaskInfo{Name: name}
		if spec, err := r.profiles.TaskSpec(ctx, name); err == nil {
			info.Agent = spec.Profile
		}
		tasks = append(tasks, info)
	}
	return tasks
}

// ActiveRuns reports Runs in flight.
func (r *Runner) ActiveRuns() int { return r.runs.ActiveRuns() }

// ActiveSessions reports the Sessions this Instance has activated: those that
// a Run holds or waits for.
func (r *Runner) ActiveSessions() int { return r.runs.ActiveSessions() }

// Draining reports whether the Runner drains: from the moment Drain has marked
// its Liveness row. Readiness probes use it to stop receiving traffic before
// the process exits.
func (r *Runner) Draining() bool { return r.runs.Draining() }
