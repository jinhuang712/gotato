package host

import (
	"context"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// PauseSession asks the Run going on a Session to stop at its next safe point,
// under key, and returns at once with how the pause stands (core.PauseState):
// the Run it holds, and whether that Run waits already or is still finishing a
// model call or Tools. core.Session.Pause says what a paused Run does, and what
// a key is. The Run keeps its Session, its Claim and its place in the
// admission, and Send reaches it as before.
//
// runID names the Run, and empty means the one going now. The pause holds the
// Session's work: when the Run completes or fails while it is paused, and
// leaves messages that a following Run takes (Send), that Run starts paused
// under the keys still held, and so does each that follows it in turn. It
// commits the first message as its prompt, and waits before it calls the model.
// When no Run follows, the pause ends with the Run, and a Run started by another
// request is not paused. AbortSession, a Drain that reaches its deadline, Close
// and the Run's own deadline end a paused Run, and the pause with it.
//
// The call waits for a Run that is still loading its Session to start, and with
// an empty runID for the Run that goes next after one that is ending, bounded by
// ctx: that Run begins with the pause, however short it is. A call whose ctx has
// ended changes nothing. A Run going on another live Instance is not paused from
// here: the call returns not_writer (NotRun, Retryable) with the writer's
// advertised address, as Send does. With no Run going anywhere, or not the one
// named, or once the Runner is closed, it returns ErrNoRun.
func (r *Runner) PauseSession(ctx context.Context, sessionID string, runID models.RunID, key string) (core.PauseState, error) {
	if err := r.pauseRefused(ctx); err != nil {
		return core.PauseState{}, err
	}
	if runID == "" {
		return r.pauseGoing(ctx, sessionID, key)
	}
	handle, err := r.runHere(ctx, sessionID)
	if err != nil {
		return core.PauseState{}, err
	}
	var state core.PauseState
	err = handle.onRun(ctx, func(live *core.Session) (err error) {
		call(r.hooks.beforePause)
		state, err = r.changePause(ctx, func() (core.PauseState, error) { return live.Pause(runID, key) })
		return err
	})
	return state, noRunIfGone(err)
}

// pauseGoing pauses the Run going on the Session, or the next one to begin.
func (r *Runner) pauseGoing(ctx context.Context, sessionID, key string) (core.PauseState, error) {
	if len(r.runs.Of(sessionID)) == 0 {
		return core.PauseState{}, r.noRunHere(ctx, sessionID)
	}
	// [SECURITY] the store answers first, so a caller it refuses cannot pause a Run.
	if err := r.reachStore(ctx, sessionID); err != nil {
		return core.PauseState{}, err
	}
	ask := &pauseAsk{key: key, refused: func() error { return r.pauseRefused(ctx) }, answered: make(chan struct{})}
	r.asks.add(sessionID, ask)
	err := r.awaitPause(ctx, sessionID, ask)
	if r.asks.drop(sessionID, ask) {
		return ask.state, ask.err
	}
	return core.PauseState{}, err
}

// awaitPause returns once a Run took ask, or with the reason why none will.
func (r *Runner) awaitPause(ctx context.Context, sessionID string, ask *pauseAsk) error {
	for !ask.hasAnswer() {
		if err := ask.refused(); err != nil {
			return err
		}
		going, changes := r.runsToCome(sessionID)
		if len(changes) == 0 {
			return r.noRunHere(ctx, sessionID)
		}
		call(r.hooks.beforePause)
		if going != nil {
			r.offerPauses(sessionID, going)
		}
		if err := awaitAny(ctx, append(changes, ask.answered)...); err != nil {
			return err
		}
	}
	return nil
}

// runsToCome returns the live Session of the Run going on the Session here, when
// there is one, and the channels of which one closes when that changes. There is
// none when no Run goes or is to come: one that only releases the Session does
// not count.
func (r *Runner) runsToCome(sessionID string) (going *core.Session, changes []<-chan struct{}) {
	for _, handle := range r.runs.Of(sessionID) {
		view := handle.view()
		if view.expected() {
			changes = append(changes, view.changed)
		}
		if view.live != nil {
			going = view.live
		}
	}
	return going, changes
}

// offerPauses gives the Run going on live the pauses that wait on its Session.
func (r *Runner) offerPauses(sessionID string, live *core.Session) {
	r.pauseMu.RLock()
	defer r.pauseMu.RUnlock()
	r.asks.offer(sessionID, live)
}

// pauseRefused says why a call may not change a pause now, nil when it may: ctx
// has ended, or the Runner is closed.
// [LIVENESS] Close stops the paused Runs once: a pause after it would hold its Run for good, and a resume would let one go on that is to be stopped.
func (r *Runner) pauseRefused(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.closed.Load() {
		return ErrNoRun
	}
	return nil
}

// ResumeSession releases key, and the Run runID, as PauseSession returned it,
// goes on from where it stopped once no key holds it. It may be repeated.
//
// A key that goes on to hold a Run that follows (PauseSession) is released by
// the ID of any Run it held: a pause can be lifted with the ID it was made with,
// at any moment. Once the following Run has begun, the state returned is that
// Run's. Before that it is empty: while the Run that is over still has its live
// Session, and while the following one waits for the Session, also behind
// another Run. That works once: a key that is held again after its release
// answers to the Run it is held on now alone. Any other Resume that comes late,
// when its Run is over, returns ErrNoRun and leaves the Runs going and waiting as
// they are. It returns not_writer as PauseSession does.
func (r *Runner) ResumeSession(ctx context.Context, sessionID string, runID models.RunID, key string) (core.PauseState, error) {
	// The key stays with the Runs admitted together, so it is on one of these
	// handles: the Run going now may be another request's (QueuePolicyWait).
	handles := r.runs.Of(sessionID)
	if len(handles) > 0 {
		if err := r.checkResumeInput(ctx, sessionID, runID); err != nil {
			return core.PauseState{}, err
		}
		if state, handled, err := r.resumeHandles(ctx, handles, runID, key); handled {
			return state, err
		}
	}
	if !slices.ContainsFunc(handles, func(handle *runHandle) bool { return handle.view().live != nil }) {
		// The one named may go on another Instance.
		return core.PauseState{}, r.noRunHere(ctx, sessionID)
	}
	return core.PauseState{}, ErrNoRun
}

// checkResumeInput refuses a resume that names no Run, or whose caller the store
// refuses.
func (r *Runner) checkResumeInput(ctx context.Context, sessionID string, runID models.RunID) error {
	// [SECURITY] the store answers first, so a caller it refuses cannot resume a Run.
	if err := r.reachStore(ctx, sessionID); err != nil {
		return err
	}
	if runID == "" {
		// [CONTRACT] a resume that names no Run is refused as core.Session.Resume refuses it, at any moment.
		return models.ErrorOf(models.CodeInvalidArgument, "host: a resume names its Run")
	}
	return nil
}

// resumeHandles releases key on the one of handles that has it from the Run runID.
// It reports handled once one did, or refused the call for another reason than
// that it has no such key.
func (r *Runner) resumeHandles(ctx context.Context, handles []*runHandle, runID models.RunID, key string) (core.PauseState, bool, error) {
	open := func(change pauseChange) (core.PauseState, error) { return r.changePause(ctx, change) }
	for _, handle := range handles {
		call(r.hooks.beforePause)
		state, err := handle.resume(runID, key, open)
		if !gone(err) {
			return state, true, err
		}
	}
	return core.PauseState{}, false, nil
}

// pauseChange is one change of the pause of a Run.
type pauseChange func() (core.PauseState, error)

// changePause makes change, unless it is refused (pauseRefused), in one step with
// that check.
func (r *Runner) changePause(ctx context.Context, change pauseChange) (core.PauseState, error) {
	r.pauseMu.RLock()
	defer r.pauseMu.RUnlock()
	if err := r.pauseRefused(ctx); err != nil {
		return core.PauseState{}, err
	}
	return change()
}

// PauseState reports how the pause of the Run going on a Session stands now.
// It returns ErrNoRun and not_writer as PauseSession does, and ErrNoRun too
// while a Run writes its end. A Run that waits for the Session is not going, so
// the keys that are to hold it are not told here.
func (r *Runner) PauseState(ctx context.Context, sessionID string) (state core.PauseState, err error) {
	handle, err := r.runHere(ctx, sessionID)
	if err != nil {
		return state, err
	}
	err = handle.onRun(ctx, func(live *core.Session) error {
		if state = live.PauseState(); state.RunID == "" {
			return ErrNoRun
		}
		return nil
	})
	return state, err
}

// noRunIfGone is ErrNoRun for the refusal of a live Session whose Run is over
// or is another one, and err otherwise.
func noRunIfGone(err error) error {
	if gone(err) {
		return ErrNoRun
	}
	return err
}

// stopPaused stops every Run that is paused, or is to be followed by a paused
// one.
func (r *Runner) stopPaused() {
	for _, handle := range r.runs.All() {
		if handle.paused() {
			handle.stop()
		}
	}
}
