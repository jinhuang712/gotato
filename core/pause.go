package core

import (
	"context"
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
	if err := a.admissionError("Pause"); err != nil {
		return PauseState{}, err
	}
	a.run.mu.Lock()
	defer a.run.mu.Unlock()
	if runID == "" {
		runID = a.run.id
	}
	if !a.run.inFlight(runID) {
		return PauseState{}, notInFlight("Pause")
	}
	a.run.pause.hold(key)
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
	if err := a.admissionError("Resume"); err != nil {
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
// one Run: the end of the Run empties it (see endPause). sessionRun.mu guards
// it.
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

// endPause ends the pause of the Run in flight. A Run that leaves its queues
// for the host leaves the keys that still hold it too, for the Run that follows
// with those messages. The caller holds mu.
func (r *sessionRun) endPause() {
	r.leftPause = nil
	if r.keeps {
		r.leftPause = r.pause.handOver(r.id)
	}
	r.pause = pauseGate{}
}

// releaseKey releases key for a caller that names the Run runID: the one in
// flight, or an earlier one the key came from. The key holds the Run in flight,
// or waits for the Run to come, or is what the last Run left. It reports whether
// the Run named had a say. The caller holds mu.
func (r *sessionRun) releaseKey(runID models.RunID, key string) bool {
	switch {
	case r.inFlight(runID), heldOn(r.pause.keys, key, runID):
		r.pause.release(key)
	case heldOn(r.initialPause, key, runID):
		delete(r.initialPause, key)
	case heldOn(r.leftPause, key, runID):
		delete(r.leftPause, key)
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
	left := a.run.leftPause
	if left == nil {
		left = a.run.initialPause
	}
	a.run.leftPause, a.run.initialPause = nil, nil
	return left
}

// seedPause makes the next Run of the Session start held by keys, which
// takePause returned from the Session of the Run before it. The Session owns
// them from then on, and Resume releases them already.
func (a *Session) seedPause(keys heldKeys) {
	a.run.mu.Lock()
	defer a.run.mu.Unlock()
	a.run.initialPause = keys
}

// inFlight reports whether the Run runID is in flight and not writing its end.
// The caller holds mu.
func (r *sessionRun) inFlight(runID models.RunID) bool {
	return runID != "" && runID == r.id && !r.ending
}

// pauseState is the PauseState now. The caller holds mu.
func (r *sessionRun) pauseState() PauseState {
	if !r.inFlight(r.id) {
		return PauseState{}
	}
	return PauseState{RunID: r.id, Keys: slices.Sorted(maps.Keys(r.pause.keys)), Waiting: r.pause.waiting}
}

// await marks the Run as waiting when it is paused, and returns the channel
// that closes as it is resumed. It returns nil when the Run is not paused.
func (r *sessionRun) await() <-chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pause.waiting = r.pause.resumed != nil
	return r.pause.resumed
}

// stopWaiting says the paused Run waits no more, since it is to end.
func (r *sessionRun) stopWaiting() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pause.waiting = false
}

// paused reports whether a key holds the Run in flight.
func (a *Session) paused() bool {
	a.run.mu.Lock()
	defer a.run.mu.Unlock()
	return a.run.pause.resumed != nil
}

// awaitResume waits until the Run is not paused. It fails when the Run is to
// end instead.
func (a *Session) awaitResume(ctx context.Context) *models.RuntimeError {
	failure := a.pauseFailure(ctx)
	for failure == nil {
		resumed := a.run.await()
		// [CONTRACT] the end of a paused Run wins over a resume that is there too, so a stopped Run makes no model call.
		if failure = a.pauseFailure(ctx); failure != nil {
			break
		}
		if resumed == nil {
			return nil
		}
		select {
		case <-resumed:
		case <-ctx.Done():
		case <-a.life.closeSignal:
		}
		failure = a.pauseFailure(ctx)
	}
	a.run.stopWaiting()
	return failure
}

// pauseFailure is why a paused Run is to end instead of waiting, nil when it is
// not. The end of ctx comes first: it says more than the close does.
func (a *Session) pauseFailure(ctx context.Context) *models.RuntimeError {
	if failure := contextFailure(ctx, "pause"); failure != nil {
		return failure
	}
	select {
	case <-a.life.closeSignal:
		// [LIVENESS] a Session that closes lets its Run finish, and one that nobody resumes would hold Close for good.
		return runtimeError(models.CodeCanceled, "pause", "the Session closed while its Run was paused", nil)
	default:
		return nil
	}
}

// holdRun stops a paused Run at this safe point until it is resumed, and reports
// whether it stopped. It fails when the Run is to end instead.
func holdRun(st *runState) (held bool, failure *models.RuntimeError) {
	if !st.a.paused() {
		return false, nil
	}
	// [DATA-LOSS] what the Run did is stored before it waits, or a crash during a long pause loses it.
	if failure := st.flushDone(); failure != nil {
		return false, failure
	}
	return true, st.a.awaitResume(st.runCtx)
}

// holdBoundary is holdRun where the Run may also take messages, with no Tool call
// open: a Steer that arrived while it waited is committed before it goes on.
func holdBoundary(st *runState, turn models.TurnNumber) (held bool, failure *models.RuntimeError) {
	if held, failure = holdRun(st); !held || failure != nil {
		return held, failure
	}
	_, failure = st.boundary(turn)
	return true, failure
}

// holdCall is holdBoundary once the request of a model call is built: the
// request is built again with what the Run took.
func holdCall(st *runState, turn models.TurnNumber, current *turnBuild) *models.RuntimeError {
	for {
		held, failure := holdRun(st)
		if failure != nil || !held {
			return failure
		}
		if _, failure = st.boundary(turn); failure != nil {
			return failure
		}
		if *current, failure = st.buildTurn(turn); failure != nil {
			return failure
		}
	}
}

// refreshHeldCall commits messages that arrived during an earlier hold,
// rebuilds current, and waits again if a pause is still active.
func refreshHeldCall(st *runState, turn models.TurnNumber, current *turnBuild) *models.RuntimeError {
	if _, failure := holdRun(st); failure != nil {
		return failure
	}
	if _, failure := st.boundary(turn); failure != nil {
		return failure
	}
	var failure *models.RuntimeError
	if *current, failure = st.buildTurn(turn); failure != nil {
		return failure
	}
	return holdCall(st, turn, current)
}
