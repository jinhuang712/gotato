package host

import (
	"cmp"
	"errors"
	"fmt"
	"time"

	"github.com/jinhuang712/gotato/runtime/host/internal/clock"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// DefaultDrainTimeout is how long Drain waits for the Runs in flight when
// Config.DrainTimeout says nothing: long enough for most Runs to finish during a
// rolling deploy.
const DefaultDrainTimeout = 10 * time.Second

// DefaultToolSetTimeout is how long Runner.Tools and Runner.SetToolActive wait
// for ToolSets when Config.ToolSetTimeout says nothing.
const DefaultToolSetTimeout = 10 * time.Second

// QueuePolicy decides what happens when a Session is busy.
type QueuePolicy string

const (
	// QueuePolicyReject fails a second concurrent Run on the same Session with
	// ErrBusy (HTTP 409).
	QueuePolicyReject QueuePolicy = "reject"
	// QueuePolicyWait queues the Run until the Session is free or the caller's
	// context ends.
	QueuePolicyWait QueuePolicy = "wait"
)

// Bounds is what guards this Instance itself: the Sessions it keeps in memory
// and what a busy Session does. They run before the Admitter (Config.Admitter),
// which is a policy of the service's own.
type Bounds struct {
	// MaxActiveSessions is the hard limit on the Sessions this Instance
	// keeps: those a Run holds, counted once however many Runs wait on them,
	// and the warm ones idling in memory. At the limit, a Run that would
	// activate another Session first evicts the longest-idle warm Session
	// (session_unloaded, why evicted) and runs. Only when every Session is
	// running a Run is it refused with ErrOverloaded, before anything is
	// loaded, claimed or created, so the load balancer can send it to another
	// Instance. A Run on a Session that is active or warm already is not
	// refused. Zero means no limit.
	MaxActiveSessions int
	// MaxWarmSessions bounds the idle Sessions this Instance keeps in memory
	// (WarmPolicy). When one more would pass it, the longest-idle warm Session
	// leaves memory (session_unloaded, why evicted); the store keeps it, and
	// its next Run loads it. A warm Session is a cache, so this is a memory
	// bound and refuses nothing. Zero means DefaultMaxWarmSessions, and a
	// negative value means no bound beyond MaxActiveSessions and the TTL. The
	// memory a warm Session takes depends on its length: about 8 KB for ten
	// Messages and 570 KB for a thousand (BenchmarkWarmSessionFootprint).
	MaxWarmSessions int
	// Queue says what a Run does on a busy Session. Empty means
	// QueuePolicyReject.
	Queue QueuePolicy
}

// DefaultMaxWarmSessions is the bound on warm Sessions when
// Bounds.MaxWarmSessions says nothing: generous for an Instance of a few
// gigabytes, and a limit all the same, so that a Runner left at its defaults
// does not hold every Session of the last hour.
const DefaultMaxWarmSessions = 10000

// Config configures a Runner.
//
// Several processes may share one Store, and so one FileStore directory:
// each is an Instance with its own name, and a Session is written by one
// Instance at a time (a Claim), whichever Instance served its last Run. To
// stop an Instance, call Drain, then shut down the HTTP server (for the package
// adapters/http: http.Server.Shutdown), then Close. Drain comes first because
// it lets the Runs in flight finish, which their open HTTP requests are waiting
// for, and ends the Session streams, which Shutdown would otherwise wait on for
// ever; Close comes last because it removes the Instance's Liveness row, after
// which the Runner writes nothing more.
type Config struct {
	// Store keeps the Sessions' Records. It may be shared by several
	// processes (see above).
	Store store.Store
	// Profiles holds the AgentProfiles and TaskSpecs the Runner serves
	// (profile.Registry). A Session looks its AgentProfile up by name each time
	// it is built, so one registered or replaced later reaches the Sessions
	// built after it, and never a Run in flight. It is required.
	Profiles *profile.Registry
	// DefaultAgent is the AgentProfile a new Session runs when its request
	// names none (RunRequest.Agent, CreateSessionRequest.Agent). Empty means
	// there is no default: such a request is refused as an unknown Agent.
	DefaultAgent string
	// Warm says how long the Instance's idle Sessions stay in memory after a
	// Run, and whether they are compacted while they idle. The zero value is
	// the default: 60 minutes, and an idle compaction.
	Warm WarmPolicy
	// TimeAwayAfter is how long a Session must have been idle before a
	// message that starts a Run is followed by a time_away notice with how
	// long it has been and the time now (F4.4). Zero means 30 minutes;
	// a negative value turns the notice off. The time is shown in the zone of
	// the AgentProfile's Compact.Location, UTC when it is nil.
	TimeAwayAfter time.Duration
	// Bounds guards the Instance's memory and says what a busy Session does
	// (Bounds).
	Bounds Bounds
	// Admitter decides whether a Run may start, once the drain and the memory
	// bound have let it through (Admitter). Nil means Limits{}: no limit. A
	// bound on the Runs in flight is Limits{MaxActiveRuns: n}.
	Admitter Admitter
	// Instance is a human-readable label for this Runner, such as a Kubernetes
	// pod name. It is not the identity: each start appends a random suffix, so
	// the name the Runner writes to the store, in its Claims, its Liveness row and
	// its session_claimed Events, is unique per process start, for example
	// "pod-0-3fa9c1d2". Runner.Instance returns that name. Empty generates a
	// whole new name. A label may therefore be the same across restarts, or
	// shared by two live processes: the new process never takes the old
	// process's Claim as its own, it goes through the holder check like any
	// other Instance, and the old process's Close removes only its own row.
	Instance string
	// Heartbeat sets how this Runner keeps its Liveness row, and how long a
	// Run waits for a Session that runs on another Instance.
	Heartbeat Heartbeat
	// Address is where a caller can reach this Instance's own endpoint, such
	// as "http://10.0.0.7:8080". It is optional. The Instance advertises it in
	// its Liveness row, so a message for a Run that this Instance writes, sent
	// to another one, is answered not_writer with this address (see Send). The
	// Runner only carries it; it never connects to one.
	Address string
	// StreamPoll is how often an idle Session stream looks in the store for
	// Events that another Instance wrote. Zero means one second; a negative
	// value turns the look off, so a stream carries only what this Instance
	// writes.
	StreamPoll time.Duration
	// ToolSetTimeout bounds how long Runner.Tools and Runner.SetToolActive
	// wait for the Agent's ToolSets to answer. Zero means DefaultToolSetTimeout;
	// a negative value means no bound beyond the caller's context. A Run does
	// not use it: a Run is bounded by its own deadline.
	ToolSetTimeout time.Duration
	// DrainTimeout is how long Drain lets the Runs in flight finish before it
	// stops them. Zero means DefaultDrainTimeout; a negative value means no
	// bound beyond the context Drain is given, which can end the wait sooner
	// in any case.
	DrainTimeout time.Duration
	// clock is what the warm TTLs, the idle compaction, the renewals and the
	// waits between two looks go by. Nil means the system clock; the tests of
	// this package set it. The bound of one call is always the system's
	// (context.WithTimeout).
	clock clock.Clock
}

// withDefaults checks the Config and returns it with the defaults of the
// settings it left zero.
func (cfg Config) withDefaults() (Config, error) {
	if err := cfg.checkRequired(); err != nil {
		return Config{}, err
	}
	bounds, err := cfg.Bounds.withDefaults()
	if err != nil {
		return Config{}, err
	}
	cfg.Bounds, cfg.Heartbeat = bounds, cfg.Heartbeat.withDefaults()
	if cfg.Admitter == nil {
		cfg.Admitter = Limits{}
	}
	// [CONTRACT] a negative MaxActiveRuns is refused, as MaxActiveSessions is, so a typo does not read as no limit.
	if v, ok := cfg.Admitter.(interface{ Validate() error }); ok {
		if err := v.Validate(); err != nil {
			return Config{}, err
		}
	}
	cfg.TimeAwayAfter = cmp.Or(cfg.TimeAwayAfter, defaultTimeAway)
	cfg.StreamPoll = cmp.Or(cfg.StreamPoll, defaultStreamPoll)
	cfg.ToolSetTimeout = cmp.Or(cfg.ToolSetTimeout, DefaultToolSetTimeout)
	cfg.DrainTimeout = cmp.Or(cfg.DrainTimeout, DefaultDrainTimeout)
	if cfg.clock == nil {
		cfg.clock = clock.System()
	}
	return cfg, nil
}

// checkRequired refuses a Config that leaves out a part a Runner needs.
func (cfg Config) checkRequired() error {
	switch {
	case cfg.Store.Records == nil:
		return errors.New("host: Store.Records is required")
	case cfg.Store.Liveness == nil:
		return errors.New("host: Store.Liveness is required")
	case cfg.Profiles == nil:
		return errors.New("host: Profiles is required")
	}
	return nil
}

func (b Bounds) withDefaults() (Bounds, error) {
	if b.MaxActiveSessions < 0 {
		return Bounds{}, errors.New("host: MaxActiveSessions cannot be negative")
	}
	b.MaxWarmSessions = cmp.Or(b.MaxWarmSessions, DefaultMaxWarmSessions)
	b.Queue = cmp.Or(b.Queue, QueuePolicyReject)
	if b.Queue != QueuePolicyReject && b.Queue != QueuePolicyWait {
		return Bounds{}, fmt.Errorf("host: unknown queue policy %q", b.Queue)
	}
	return b, nil
}
