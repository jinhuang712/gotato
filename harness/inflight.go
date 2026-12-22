package harness

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// This file takes a Run of a Session from its reservation to its end: it marks
// each step in the runLedger, and tells the pauses and the Clients.

// isRunning reports whether a Run of the Session is in flight here.
func (h *Harness) isRunning(id string) bool { return h.ledger.isRunning(id) }

// isAdmitted reports whether this Instance holds an active Run admission
// (including any follow-on Runs) for the Session.
func (h *Harness) isAdmitted(id string) bool { return h.ledger.isAdmitted(id) }

// runningHere lists the Sessions with a Run in flight here, sorted. A Run that
// was stopped counts until its letter is written.
func (h *Harness) runningHere() []contract.RunningSession {
	running := h.titlesInFlight()
	for i := range running {
		running[i].Pause = h.pauseOf(h.ctx, running[i].ID)
	}
	return running
}

// titlesInFlight is runningHere without the pauses. The mu of the runLedger is
// held for neither these nor the titles.
// [CONCURRENCY] a stopped Run counts, since another Daemon that starts the Session's next Run before the letter is written would write it too.
func (h *Harness) titlesInFlight() []contract.RunningSession {
	var running []contract.RunningSession
	for _, id := range h.ledger.unsettledIDs() {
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
	return h.ledger.reserve(id)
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

// waitForEnding returns once no Run of the Session is in flight here. It
// waits for a Run that has already stored its run_ended and refuses any other
// with host.ErrBusy.
func (h *Harness) waitForEnding(ctx context.Context, id string) error {
	for {
		wait, busy := h.ledger.inFlight(id)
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
	h.ledger.withAdmission(id, func(admit *runAdmission) { admit.launched = true })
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
	// The pauses go first, so the Session is not seen free before they are over.
	over = h.pauses.leaveLocked(id)
	return over, h.ledger.endAdmission(id)
}

// unreserve gives back a reservation that no launch took over.
func (h *Harness) unreserve(id string) {
	over, _ := h.endAdmission(id)
	h.leavePauses(id, over)
	// [LIVENESS] the reservation counted an admission that will not run, and Close would wait for it.
	h.ledger.done()
}

// runStarted marks the Run as the one in flight of the Session: the Run a
// launch reserved for, or one the runtime started by itself with the messages
// a Run left queued. A run_started the watch reads after its Run ended marks
// nothing.
// [CONCURRENCY] the launch and the watch read the same Run in two streams, in either order.
func (h *Harness) runStarted(id string, run models.RunID) {
	before, marked := h.ledger.runStarted(id, run)
	if !marked {
		return
	}
	h.noteStarted(id, before, run)
	h.moveStreams()
	h.hub.send(contract.NoticeSessions)
}

// runEnded marks the Run of the Session as ended when it is the one in
// flight: a run_ended read late never clears the mark of the Run that followed
// it, nor of a launch that waits for its Run to start. An empty run is a
// launched Run that never started.
func (h *Harness) runEnded(id string, run models.RunID) {
	h.ledger.runEnded(id, run)
	h.hub.send(contract.NoticeSessions)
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
