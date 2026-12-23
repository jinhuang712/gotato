package host

import "github.com/jinhuang712/gotato/models"

// abortIfStopped aborts a Run that was stopped before its live Session had a
// Run to abort: Session.Abort is a no-op until the Run starts. The run-start
// hook that startRun installs calls it.
func (h *runHandle) abortIfStopped() {
	h.mu.Lock()
	stopped, live := h.run.stopped, h.run.live
	h.mu.Unlock()
	if stopped && live != nil {
		live.Abort()
	}
}

// stop aborts a started Run, or the pre-start wait when none started yet.
//
// Once the live Session is built, the Run is stopped only through Abort, never
// by canceling the context Prompt waits on: Prompt then returns the settled
// canceled result, with its RunID, usage and metrics, instead of giving up on
// it. A stop that lands before the Session has a Run to abort is kept, and
// abortIfStopped applies it at run_start. Before the live Session exists,
// canceling the context is what reaches a Run that is waiting for the
// Session lock or loading the Session.
//
// A stop of a Run that has settled is kept for the Run that follows it.
func (h *runHandle) stop() { h.stopRun("") }

// stopRun is stop for the Run runID alone. It reports false, and stops nothing,
// when that Run is not the one going: it has settled, or it is another one. An
// empty runID is whatever Run the handle has.
// [CONCURRENCY] the Run is named and stopped in one step under mu, so the Run that follows the one named is never stopped for it.
func (h *runHandle) stopRun(runID models.RunID) bool {
	h.mu.Lock()
	run := &h.run
	if runID != "" && (run.settled || run.id != runID) {
		h.mu.Unlock()
		return false
	}
	if run.settled {
		h.stopNext = true
		h.mu.Unlock()
		return true
	}
	run.stopped = true
	live, cancel := run.live, run.cancel
	h.mu.Unlock()
	if live != nil {
		live.Abort()
	} else {
		cancel()
	}
	return true
}

// markSettled says the Run has ended, so a stop that comes now is not for it.
// [DATA-LOSS] it comes as soon as the Run has ended, or a late AbortRun of it drops the messages it left.
func (h *runHandle) markSettled() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.run.settled = true
}

// stopForDrain stops the Run because the drain reached its deadline.
func (h *runHandle) stopForDrain() {
	h.mu.Lock()
	h.drained = true
	h.mu.Unlock()
	h.stop()
}

// going reports whether the Run has started and has not settled.
func (h *runHandle) going() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.run.id != "" && !h.run.settled
}

// stoppedByDrain reports whether the drain stopped this Run.
func (h *runHandle) stoppedByDrain() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.drained
}

// isStopped reports whether a Stop reached the Run, or came once it had settled
// and is for what follows it.
func (h *runHandle) isStopped() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.run.stopped || h.stopNext
}
