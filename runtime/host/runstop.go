package host

import (
	"context"
	"sync"

	"github.com/jinhuang712/gotato/models"
)

// runStop holds the stop, settle and RunID state of one admitted Run.
// It is embedded in runHandle; its mutex also guards the handle's non-I/O state.
type runStop struct {
	// mu guards the state of the Run, and is never held across a call that may
	// read or write the store, so a call that takes it alone answers at once.
	mu      sync.Mutex
	runID   models.RunID
	abort   func()
	cancel  context.CancelFunc
	stopped bool
	// settled says the Run the handle admitted has ended and only its save and
	// release remain (or a follow-on Run is to take its place). A stop that
	// arrives now is not for that Run: stopNext keeps it for the follow-on Run.
	settled  bool
	stopNext bool
	// drained says the drain stopped this Run at its deadline.
	drained bool
}

// attachAbort installs the started-Run cancellation path. Until it is
// installed, cancel stops the pre-start wait instead.
func (s *runStop) attachAbort(abort func()) {
	s.mu.Lock()
	s.abort = abort
	s.mu.Unlock()
}

// abortIfStopped aborts a Run that was stopped before its live Session had a
// Run to abort: Session.Abort is a no-op until the Run starts. The run-start
// hook that startRun installs calls it.
func (s *runStop) abortIfStopped() {
	s.mu.Lock()
	stopped, abort := s.stopped, s.abort
	s.mu.Unlock()
	if stopped && abort != nil {
		abort()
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
func (s *runStop) stop() { s.stopRun("") }

// stopRun is stop for the Run runID alone. It reports false, and stops nothing,
// when that Run is not the one going: it has settled, or it is another one. An
// empty runID is whatever Run the handle has.
// [CONCURRENCY] the Run is named and stopped in one step under mu, so the Run that follows the one named is never stopped for it.
func (s *runStop) stopRun(runID models.RunID) bool {
	s.mu.Lock()
	if runID != "" && (s.settled || s.runID != runID) {
		s.mu.Unlock()
		return false
	}
	if s.settled {
		s.stopNext = true
		s.mu.Unlock()
		return true
	}
	s.stopped = true
	abort := s.abort
	cancel := s.cancel
	s.mu.Unlock()
	switch {
	case abort != nil:
		abort()
	case cancel != nil:
		cancel()
	}
	return true
}

// markSettled says the Run has ended, so a stop that comes now is not for it.
// [DATA-LOSS] it comes as soon as the Run has ended, or a late AbortRun of it drops the messages it left.
func (s *runStop) markSettled() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settled = true
}

// stopForDrain stops the Run because the drain reached its deadline.
func (s *runStop) stopForDrain() {
	s.mu.Lock()
	s.drained = true
	s.mu.Unlock()
	s.stop()
}

// going reports whether the Run has started and has not settled.
func (s *runStop) going() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runID != "" && !s.settled
}

// stoppedByDrain reports whether the drain stopped this Run.
func (s *runStop) stoppedByDrain() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.drained
}

// isStopped reports whether a Stop reached the Run, or came once it had settled
// and is for what follows it.
func (s *runStop) isStopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopped || s.stopNext
}

// rearmLocked readies the stop state for the Run that follows a settled one.
// The caller holds mu.
func (s *runStop) rearmLocked(cancel context.CancelFunc) {
	s.runID, s.abort, s.cancel = "", nil, cancel
	// A stop that reached the settled Run is over with it; one that came after
	// the Run settled is for this one.
	s.stopped, s.stopNext, s.settled = s.stopNext, false, false
}
