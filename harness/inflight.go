package harness

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync/atomic"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// This file marks which Run of each Session is in flight, from the
// reservation of a Run to its end.

// runAdmission tracks an admitted Run and any follow-on Runs that inherit its
// pins until the Runner releases the admission.
type runAdmission struct {
	launched     bool
	workspace    string
	hasWorkspace bool
	// remember says whether the Run rememberRun has the remember tool, once
	// hasRemember is true. rememberRun is empty until the first Run starts.
	remember    bool
	hasRemember bool
	rememberRun models.RunID
	// toldSegment is the number of the last Segment the model was told of, or
	// that the Record held when the Run was admitted (segmentNoticePreparer).
	toldSegment int
	changed     chan struct{}
}

// isRunning reports whether a Run of the Session is in flight here.
func (h *Harness) isRunning(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, running := h.running[id]
	return running
}

// isAdmitted reports whether this Instance holds an active Run admission
// (including any follow-on Runs) for the Session.
func (h *Harness) isAdmitted(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, admitted := h.admissions[id]
	return admitted
}

// runningHere lists the Sessions with a Run in flight here, sorted. A Run that
// was stopped counts until its letter is written.
func (h *Harness) runningHere() []contract.RunningSession {
	running := h.titlesInFlight()
	for i := range running {
		running[i].Pause = h.pauseOf(h.ctx, running[i].ID)
	}
	return running
}

// inFlightIDs are the Sessions with a Run in flight or admitted here, and the
// runGen they were read at: none was added for as long as it stays the same.
func (h *Harness) inFlightIDs() (active map[string]bool, gen uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	active = make(map[string]bool, len(h.running)+len(h.admissions))
	for id := range h.running {
		active[id] = true
	}
	for id := range h.admissions {
		active[id] = true
	}
	return active, h.runGen.Load()
}

// titlesInFlight is runningHere without the pauses. mu is held for neither
// these nor the titles.
// [CONCURRENCY] a stopped Run counts, since another Daemon that starts the Session's next Run before the letter is written would write it too.
func (h *Harness) titlesInFlight() []contract.RunningSession {
	h.mu.Lock()
	ids := slices.Collect(maps.Keys(h.running))
	ids = append(ids, slices.Collect(maps.Keys(h.admissions))...)
	for id, letter := range h.stops {
		select {
		case <-letter.done:
		default:
			ids = append(ids, id)
		}
	}
	h.mu.Unlock()
	slices.Sort(ids)
	var running []contract.RunningSession
	for _, id := range slices.Compact(ids) {
		f, _ := h.sessions.get(id)
		running = append(running, contract.RunningSession{ID: id, Title: f.shownTitle()})
	}
	return running
}

// reserve marks a Run admission for the Session as in flight, or refuses it.
func (h *Harness) reserve(id string) error {
	if h.runner.Draining() {
		return host.ErrDraining
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.draining {
		return host.ErrDraining
	}
	if _, busy := h.inFlightLocked(id); busy {
		return host.ErrBusy
	}
	h.runGen.Add(1)
	h.admissions[id] = &runAdmission{changed: make(chan struct{})}
	h.running[id] = ""
	h.ended[id] = make(chan struct{})
	h.runs.Add(1)
	return nil
}

// reserveOrWait reserves a Run of the Session. When the active Run has already
// stored its run_ended, it waits for the admission to release or advance to a
// follow-on Run instead of spuriously returning busy.
func (h *Harness) reserveOrWait(ctx context.Context, id string) error {
	for {
		if err := h.reserve(id); !errors.Is(err, host.ErrBusy) {
			return err
		}
		if err := h.waitForEnding(ctx, id); err != nil {
			return err
		}
	}
}

// inFlightLocked reports whether a Run of the Session is in flight here, with
// a channel closed when it changes state or releases. The channel is nil for a
// reservation that has not launched yet; the caller holds mu.
func (h *Harness) inFlightLocked(id string) (wait <-chan struct{}, busy bool) {
	if admit, ok := h.admissions[id]; ok {
		if admit.launched {
			return admit.changed, true
		}
		return nil, true
	}
	_, running := h.running[id]
	return h.ended[id], running
}

// waitForEnding returns once no Run of the Session is in flight here. It
// waits for a Run that has already stored its run_ended and refuses any other
// with host.ErrBusy.
func (h *Harness) waitForEnding(ctx context.Context, id string) error {
	for {
		h.mu.Lock()
		wait, busy := h.inFlightLocked(id)
		h.mu.Unlock()
		if !busy {
			return nil
		}
		if wait == nil || !h.lastRunEnded(ctx, id) {
			// [FAILURE-CLASS] a canceled wait cannot read the Record, so it answers canceled and not busy.
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("harness: wait for the last run: %w", err)
			}
			return host.ErrBusy
		}
		select {
		case <-wait:
		case <-ctx.Done():
			return fmt.Errorf("harness: wait for the last run: %w", ctx.Err())
		}
	}
}

// lastRunEnded reports whether the Session's Record, read through the
// Runner, says the last Run of the Session ended.
func (h *Harness) lastRunEnded(ctx context.Context, id string) bool {
	doc, err := h.runner.Record(ctx, id)
	if err != nil {
		return false
	}
	runs := doc.Runs
	return len(runs) > 0 && !runs[len(runs)-1].EndedAt.IsZero()
}

// markLaunched marks the Session's reserved admission as handed to the Runner.
func (h *Harness) markLaunched(id string) {
	h.mu.Lock()
	if admit := h.admissions[id]; admit != nil {
		admit.launched = true
	}
	h.mu.Unlock()
}

// clearAdmission releases the Session's admission reservation and clears any
// orphaned running state whose run_ended event was skipped, then notifies waiters.
func (h *Harness) clearAdmission(id string) {
	over, inFlight := h.endAdmission(id)
	h.leavePauses(id, over)
	if inFlight {
		h.hub.send(contract.NoticeSessions)
	}
}

// endAdmission takes back the reservation of the Session and any mark of its
// Run, and reports whether there was one. It names the pauses that are over with
// it, for leavePauses.
// [CONCURRENCY] all in one step, or the pause of a Run admitted in between would end with the Run before it. pauses.mu comes before mu, as in addHeld.
func (h *Harness) endAdmission(id string) (over []string, inFlight bool) {
	h.pauses.mu.Lock()
	defer h.pauses.mu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	_, running := h.running[id]
	h.clearRun(id)
	admitted := h.clearAdmissionLocked(id)
	return h.pauses.leaveLocked(id), running || admitted
}

func (h *Harness) clearAdmissionLocked(id string) bool {
	if admit, ok := h.admissions[id]; ok {
		close(admit.changed)
		delete(h.admissions, id)
		return true
	}
	return false
}

// unreserve gives back a reservation that no launch took over.
func (h *Harness) unreserve(id string) {
	over, _ := h.endAdmission(id)
	h.leavePauses(id, over)
	// [LIVENESS] the reservation counted an admission that will not run, and Close would wait for it.
	h.runs.Done()
}

// runStarted marks the Run as the one in flight of the Session: the Run a
// launch reserved for, or one the runtime started by itself with the messages
// a Run left queued. A run_started the watch reads after its Run ended marks
// nothing.
// [CONCURRENCY] the launch and the watch read the same Run in two streams, in either order.
func (h *Harness) runStarted(id string, run models.RunID) {
	h.mu.Lock()
	owner, ok := h.running[id]
	switch {
	case h.lastEnded[id] == run, ok && owner == run:
		h.mu.Unlock()
		return
	case !ok:
		h.runGen.Add(1)
		h.ended[id] = make(chan struct{})
	}
	h.running[id] = run
	before := h.lastEnded[id]
	if admit := h.admissions[id]; admit != nil {
		admit.launched = true
		if admit.rememberRun == "" {
			admit.rememberRun = run
		}
		close(admit.changed)
		admit.changed = make(chan struct{})
	}
	h.mu.Unlock()
	h.noteStarted(id, before, run)
	h.moveStreams()
	h.hub.send(contract.NoticeSessions)
}

// runEnded marks the Run of the Session as ended when it is the one in
// flight: a run_ended read late never clears the mark of the Run that followed
// it, nor of a launch that waits for its Run to start. An empty run is a
// launched Run that never started.
// [CONCURRENCY] the check of the Run in flight and its clear are one step under mu, so a late run_ended never clears the Run that followed.
func (h *Harness) runEnded(id string, run models.RunID) {
	h.mu.Lock()
	if run != "" {
		if h.lastEnded == nil {
			h.lastEnded = map[string]models.RunID{}
		}
		h.lastEnded[id] = run
	}
	if owner, ok := h.running[id]; ok && owner == run {
		h.clearRun(id)
	}
	h.mu.Unlock()
	h.hub.send(contract.NoticeSessions)
}

// clearRun forgets the Run of the Session in flight; the caller holds mu.
func (h *Harness) clearRun(id string) {
	delete(h.running, id)
	if ended, ok := h.ended[id]; ok {
		close(ended)
		delete(h.ended, id)
	}
}

// errQueueMissed signals that Runner.Send attempted a fallback Run while the
// Harness requested queue-only delivery to an active Run.
var errQueueMissed = errors.New("harness: no active run for queued message")

type (
	runLeaseKey  struct{}
	queueOnlyKey struct{}
)

// runLease passes the release of a launch's pins to the Runner.
type runLease struct {
	release func()
	taken   atomic.Bool
}

func (l *runLease) take() (func(), bool) {
	// [CONCURRENCY] admission and launch cleanup can transfer the release only once.
	if !l.taken.CompareAndSwap(false, true) {
		return nil, false
	}
	return l.release, true
}

// runAdmitter enforces queue-only Send guards and transfers a launch's pins
// (including any Config.Admitter release) to the Runner's admission lifetime.
type runAdmitter struct{}

var _ host.Admitter = runAdmitter{}

// Admit checks queue-only guards and takes the launch lease under the Runner's
// table lock using only the context and an atomic operation.
func (runAdmitter) Admit(ctx context.Context, _ host.Admission, _ host.Load) (func(), error) {
	if _, ok := ctx.Value(queueOnlyKey{}).(bool); ok {
		return nil, errQueueMissed
	}
	if lease, ok := ctx.Value(runLeaseKey{}).(*runLease); ok {
		if release, ok := lease.take(); ok {
			return release, nil
		}
	}
	return nil, nil
}
