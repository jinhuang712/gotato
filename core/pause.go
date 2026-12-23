package core

import (
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/models"
)

// PauseState is how the pause of a Session's Run stands at one moment.
type PauseState struct {
	// RunID is the Run in flight, empty with none or with one that is writing
	// its end.
	RunID models.RunID
	// Keys are the keys the Run is paused under, sorted. With none it goes on.
	Keys []string
	// Waiting says the paused Run has stopped at a safe point: no model call,
	// Tool or Extension of it is in flight. A paused Run that does not wait yet
	// is finishing what it had begun.
	Waiting bool
}

// Pause asks the Run in flight to stop at its next safe point, under key, and
// returns at once with how the pause stands: it never waits for the model call
// or the Tools in flight, which finish first (PauseState.Waiting).
//
// A paused Run begins no model call and starts no Tool: the Tool calls of a
// reply that arrives meanwhile wait, before their Pre chain. It
// is the same Run once it is resumed: nothing is added to the Transcript, no
// Event says it paused, and no Turn is repeated. Its messages keep their way
// in: a Steer or an Interrupt that arrives while the Run waits does not resume
// it, and is committed before its next model call. A reply that ends the Run
// still ends it. A model call is in flight until the Model is done with it, its
// own retries and backoff included, and so is a TurnPreparer at work, such as a
// compaction.
//
// Each key holds the Run on its own, and the Run goes on when Resume has
// released the last one. A key is the caller's label for one reason to pause;
// pausing again under a key that is held changes nothing. The keys belong to
// the work of the Run: they end with it, and a later Run is not paused by them.
// The Runs they go on to hold are those a host starts for the messages a held
// Run left queued as it completed or failed, one after the other, until the key
// is released or no Run follows (host.Runner.PauseSession). The keys are not
// stored, so a crash loses the pause as it loses the Run. The time a Run waits
// counts toward its deadline; Abort, the end of its ctx and Close end it, as
// canceled, or deadline_exceeded when its deadline passed.
//
// runID names the Run to pause, and empty means the one in flight. Pause fails
// with invalid_state when that Run is not in flight, or is writing its end.
func (a *Session) Pause(runID models.RunID, key string) (PauseState, error) {
	if key == "" {
		// [CONTRACT] callers that leave the key out would share one hold, and each would release the others'.
		return PauseState{}, runtimeError(models.CodeInvalidArgument, "Pause", "a pause needs a key", nil)
	}
	// [LIVENESS] a Session that closes ends its paused Run, so it takes no pause.
	if err := a.life.admissionError("Pause"); err != nil {
		return PauseState{}, err
	}
	a.run.mu.Lock()
	defer a.run.mu.Unlock()
	r := a.run.current
	if r == nil || r.ending || (runID != "" && runID != r.id) {
		return PauseState{}, notInFlight("Pause")
	}
	r.pause.hold(key)
	return a.run.pauseState(), nil
}

// Resume releases key, and the Run goes on from where it stopped once no key
// is left. A key that is not held is no error, so a Resume may be repeated.
//
// runID names the Run, as Pause returned it, and is required. A key that went
// on to hold a Run that follows is released by the ID of any Run it held, until
// it is released once; before that Run begins, the state returned is the zero
// one. Any other Resume that comes late, when its Run is over, fails with
// invalid_state and leaves the pause of the Run that follows alone. It fails
// with session_closing or session_closed once the Session closes, which ends a
// paused Run.
func (a *Session) Resume(runID models.RunID, key string) (PauseState, error) {
	if runID == "" {
		// [CONTRACT] a late Resume that names no Run would release the pause of a later one.
		return PauseState{}, runtimeError(models.CodeInvalidArgument, "Resume", "a resume names its Run", nil)
	}
	// [CONTRACT] a Session that closes ends its paused Run, so a resume it took would promise a Run that does not go on.
	if err := a.life.admissionError("Resume"); err != nil {
		return PauseState{}, err
	}
	a.run.mu.Lock()
	defer a.run.mu.Unlock()
	if !a.run.releaseKey(runID, key) {
		return PauseState{}, notInFlight("Resume")
	}
	return a.run.pauseState(), nil
}

// PauseState reports how the pause of the Run in flight stands now. It is the
// zero PauseState with no Run in flight.
func (a *Session) PauseState() PauseState {
	a.run.mu.Lock()
	defer a.run.mu.Unlock()
	return a.run.pauseState()
}

// heldKeys are the keys that hold a Run, each with the Runs before it that the
// key held already: none for a key of the Run itself. It is an alias because the
// host names the type too (see internal/hostlink).
type heldKeys = map[string]map[models.RunID]struct{}

// heldOn reports whether keys has key from the earlier Run runID.
func heldOn(keys heldKeys, key string, runID models.RunID) bool {
	_, held := keys[key][runID]
	return held
}

// pauseGate stops a Run at its safe points while a key is held. It belongs to
// one Run, whose end empties it (beginEnd). sessionRun.mu guards it.
type pauseGate struct {
	keys heldKeys
	// resumed is closed when the last key goes; it is nil while there is none.
	resumed chan struct{}
	// waiting says the Run has stopped at a safe point.
	waiting bool
}

// newPauseGate is the gate of a Run that starts held by keys, open with none.
func newPauseGate(keys heldKeys) pauseGate {
	if len(keys) == 0 {
		return pauseGate{}
	}
	return pauseGate{keys: keys, resumed: make(chan struct{})}
}

// hold adds key. One that is held already keeps the Runs it came from.
func (g *pauseGate) hold(key string) {
	if g.resumed == nil {
		*g = newPauseGate(heldKeys{key: nil})
	}
	if _, held := g.keys[key]; !held {
		g.keys[key] = nil
	}
}

// release removes key with the Runs it came from, and lets the Run go on when
// it was the last.
func (g *pauseGate) release(key string) {
	delete(g.keys, key)
	if g.resumed != nil && len(g.keys) == 0 {
		close(g.resumed)
		*g = pauseGate{}
	}
}

// handOver returns the keys held, as they hold the Run that follows the Run
// runID: that one is now among the Runs each came from.
func (g *pauseGate) handOver(runID models.RunID) heldKeys {
	left := make(heldKeys, len(g.keys))
	for key, from := range g.keys {
		left[key] = map[models.RunID]struct{}{runID: {}}
		maps.Copy(left[key], from)
	}
	return left
}

// releaseKey releases key for a caller that names the Run runID: the one in
// flight, or an earlier one the key came from. The key holds the Run in flight,
// or waits for the next one, or is what the last Run left. It reports whether
// the Run named had a say. The caller holds mu.
func (s *sessionRun) releaseKey(runID models.RunID, key string) bool {
	r := s.current
	switch {
	case r != nil && (runID == r.id && !r.ending || heldOn(r.pause.keys, key, runID)):
		r.pause.release(key)
	case heldOn(s.seeded, key, runID):
		delete(s.seeded, key)
	case heldOn(s.left, key, runID):
		delete(s.left, key)
	default:
		return false
	}
	return true
}

// takePause removes and returns the keys the last Run left, or those of
// seedPause when no Run began to take them. It is for a host that set
// withQueueHandoff, with takeQueued.
func (a *Session) takePause() heldKeys {
	a.run.mu.Lock()
	defer a.run.mu.Unlock()
	left := a.run.left
	if left == nil {
		left = a.run.seeded
	}
	a.run.left, a.run.seeded = nil, nil
	return left
}

// seedPause makes the next Run of the Session start held by keys, which
// takePause returned from the Session of the Run before it. The Session owns
// them from then on, and Resume releases them already.
func (a *Session) seedPause(keys heldKeys) {
	a.run.mu.Lock()
	defer a.run.mu.Unlock()
	a.run.seeded = keys
}

// pauseState is the PauseState now. The caller holds mu.
func (s *sessionRun) pauseState() PauseState {
	r := s.current
	if r == nil || r.ending {
		return PauseState{}
	}
	return PauseState{RunID: r.id, Keys: slices.Sorted(maps.Keys(r.pause.keys)), Waiting: r.pause.waiting}
}

// await marks the Run as waiting when it is paused, and returns the channel
// that closes as it is resumed. It returns nil when the Run is not paused.
func (r *run) await() <-chan struct{} {
	r.s.run.mu.Lock()
	defer r.s.run.mu.Unlock()
	r.pause.waiting = r.pause.resumed != nil
	return r.pause.resumed
}

// stopWaiting says the paused Run waits no more, since it is to end.
func (r *run) stopWaiting() {
	r.s.run.mu.Lock()
	defer r.s.run.mu.Unlock()
	r.pause.waiting = false
}

// paused reports whether a key holds the Run.
func (r *run) paused() bool {
	r.s.run.mu.Lock()
	defer r.s.run.mu.Unlock()
	return r.pause.resumed != nil
}

// awaitResume waits until the Run is not paused. It fails when the Run is to
// end instead.
func (r *run) awaitResume() *models.RuntimeError {
	for {
		resumed := r.await()
		// [CONTRACT] the end of a paused Run wins over a resume that is there too, so a stopped Run makes no model call.
		if failure := r.pauseFailure(); failure != nil {
			r.stopWaiting()
			return failure
		}
		if resumed == nil {
			return nil
		}
		select {
		case <-resumed:
		case <-r.ctx.Done():
		case <-r.s.life.closeSignal:
		}
	}
}

// pauseFailure is why a paused Run is to end instead of waiting, nil when it is
// not. The end of its ctx comes first: it says more than the close does.
func (r *run) pauseFailure() *models.RuntimeError {
	if failure := contextFailure(r.ctx, "pause"); failure != nil {
		return failure
	}
	select {
	case <-r.s.life.closeSignal:
		// [LIVENESS] a Session that closes lets its Run finish, and one that nobody resumes would hold Close for good.
		return runtimeError(models.CodeCanceled, "pause", "the Session closed while its Run was paused", nil)
	default:
		return nil
	}
}

// hold stops a paused Run at this safe point until it is resumed, and reports
// whether it stopped. It fails when the Run is to end instead.
func (r *run) hold() (held bool, failure *models.RuntimeError) {
	if !r.paused() {
		return false, nil
	}
	// [DATA-LOSS] what the Run did is stored before it waits, or a crash during a long pause loses it.
	if failure := r.flushDone(); failure != nil {
		return false, failure
	}
	return true, r.awaitResume()
}

// holdBoundary is hold where the Run may also take messages, with no Tool call
// open: a Steer that arrived while it waited is committed before it goes on.
func (r *run) holdBoundary() *models.RuntimeError {
	if held, failure := r.hold(); !held || failure != nil {
		return failure
	}
	return r.boundary()
}
