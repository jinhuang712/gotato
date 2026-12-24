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
// each step in the sessionBook, and tells the pauses and the Clients.

// isRunning reports whether a Run of the Session goes here at this moment, or is
// about to start. Between a Run and the one that follows it none does, though
// the Session is admitted all along.
func (h *Harness) isRunning(id string) bool { return h.sessions.isRunning(id) }

// isAdmitted reports whether the Session is at work here: from the reservation
// of a Run until the last that follows on from it let go.
func (h *Harness) isAdmitted(id string) bool { return h.sessions.isAdmitted(id) }

// runningHere lists the Sessions with a Run in flight here, sorted. A Run that
// was stopped counts until its letter is written.
func (h *Harness) runningHere() []contract.RunningSession {
	running := h.titlesInFlight()
	for i := range running {
		running[i].Pause = h.pauseOf(h.ctx, running[i].ID)
	}
	return running
}

// titlesInFlight is runningHere without the pauses. The mu of the sessionBook is
// held for neither these nor the titles.
// [CONCURRENCY] a stopped Run counts, since another Daemon that starts the Session's next Run before the letter is written would write it too.
func (h *Harness) titlesInFlight() []contract.RunningSession {
	var running []contract.RunningSession
	for _, id := range h.sessions.unfinishedIDs() {
		f, _ := h.sessions.factsOf(id)
		running = append(running, contract.RunningSession{ID: id, Title: f.title})
	}
	return running
}

// reserve marks a Run admission for the Session as in flight, or refuses it.
func (h *Harness) reserve(id string) error {
	if h.runner.Draining() {
		return host.ErrDraining
	}
	return h.sessions.reserve(id)
}

// reserveOrWait reserves a Run of the Session. A Run that has stored its
// run_ended and still holds the admission is over for a Client, so it is waited
// for, and only one that goes on is busy.
func (h *Harness) reserveOrWait(ctx context.Context, id string) error {
	for {
		if err := h.reserve(id); !errors.Is(err, errRunInFlight) {
			return err
		}
		if err := h.waitForEnding(ctx, id); err != nil {
			return err
		}
	}
}

// waitForEnding returns once no Run of the Session is in flight here. It
// waits for a Run that has already stored its run_ended and refuses any other
// with errRunInFlight.
func (h *Harness) waitForEnding(ctx context.Context, id string) error {
	for {
		wait, busy := h.sessions.busy(id)
		if !busy {
			return nil
		}
		if wait == nil || !h.lastRunEnded(ctx, id) {
			// [FAILURE-CLASS] a canceled wait cannot read the Record, so it answers canceled and not busy.
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("harness: wait for the last run: %w", err)
			}
			return errRunInFlight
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

// stopWork stops what is in flight of the Session here: the Run the Runner has,
// or one that is only reserved. One that did not start yet is refused with why.
func (h *Harness) stopWork(ctx context.Context, id string, why *models.RuntimeError) error {
	if h.sessions.noteStop(id, why) {
		return nil
	}
	return h.runner.AbortSession(ctx, id)
}

// clearAdmission ends what is in flight of the Session, once its admission is
// released, and tells the pauses and the Clients.
func (h *Harness) clearAdmission(id string) {
	over, inFlight := h.endAdmission(id)
	h.leavePauses(id, over)
	if inFlight {
		h.hub.send(contract.NoticeSessions)
	}
}

// endAdmission ends what is in flight of the Session, and reports whether that was
// anything. It names the pauses that are over with it, for leavePauses.
func (h *Harness) endAdmission(id string) (over []string, inFlight bool) {
	over = h.pauses.leave(id, func() { inFlight = h.sessions.endAdmission(id) })
	return over, inFlight
}

// unreserve gives back a reservation that no launch took over.
func (h *Harness) unreserve(id string) {
	over, _ := h.endAdmission(id)
	h.leavePauses(id, over)
	// [LIVENESS] the reservation counted an admission that will not run, and Close would wait for it.
	h.sessions.done()
}

// runStarted marks the Run as the one in flight of the Session: the Run a
// launch reserved for, or one the runtime started by itself with the messages
// a Run left queued. A run_started the watch reads after its Run ended, or
// after the admission did, marks nothing.
// [CONCURRENCY] the launch and the watch read the same Run in two streams, in either order.
func (h *Harness) runStarted(id string, run models.RunID) {
	before, marked := h.sessions.runStarted(id, run)
	if !marked {
		return
	}
	h.pauses.noteStarted(id, before, run, h.isAdmitted)
	h.moveStreams()
	h.hub.send(contract.NoticeSessions)
}

// runEnded marks the Run of the Session as ended when it is the one in
// flight: a run_ended read late never clears the mark of the Run that followed
// it, nor of a launch that waits for its Run to start. An empty run is a
// launched Run that never started.
func (h *Harness) runEnded(id string, run models.RunID) {
	h.sessions.runEnded(id, run)
	h.hub.send(contract.NoticeSessions)
}

// runLeaseKey is the key of a launch's runLease in the context of its Run.
type runLeaseKey struct{}

// runLease passes the release of a launch's pins to the Runner. handOver is
// asked as the Runner admits the Run, and refuses one that was stopped by then.
type runLease struct {
	handOver func() error
	release  func()
	taken    atomic.Bool
}

func (l *runLease) take() (func(), bool) {
	// [CONCURRENCY] admission and launch cleanup can transfer the release only once.
	if !l.taken.CompareAndSwap(false, true) {
		return nil, false
	}
	return l.release, true
}

// runAdmitter hands a launch's pins, with the release of Config.Admitter, to the
// Runner, which holds them for as long as the admission lasts.
type runAdmitter struct{}

var _ host.Admitter = runAdmitter{}

// Admit takes the lease of the launch.
// [CONCURRENCY] the Runner holds the lock of its table meanwhile, so nothing here waits, and a stop that finds the Run handed over finds it in that table.
func (runAdmitter) Admit(ctx context.Context, _ host.Admission, _ host.Load) (func(), error) {
	lease, ok := ctx.Value(runLeaseKey{}).(*runLease)
	if !ok {
		return nil, nil
	}
	if err := lease.handOver(); err != nil {
		return nil, err
	}
	if release, ok := lease.take(); ok {
		return release, nil
	}
	return nil, nil
}
