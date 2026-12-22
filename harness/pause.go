package harness

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// This file pauses the Run of a Session with those of the helpers it depends
// on, and resumes them. The Runner holds one Run under a key; which Runs a
// pause reaches is decided here, and holds.go keeps what each holds and says
// when it is over.

// pauseUndoTimeout bounds how long a pause that failed takes to let go of the
// Runs it held by then.
const pauseUndoTimeout = 5 * time.Second

// pauseRun answers POST RoutePause.
func (h *Harness) pauseRun(w http.ResponseWriter, r *http.Request) {
	if h.heldRemotely(w, r) {
		return
	}
	id := r.PathValue("id")
	var err error
	if h.servesDesk(r) {
		err = h.pauseDesk(r.Context(), id)
	} else {
		var made pauseMade
		if made, err = h.pause(r.Context(), personHold(id), id, ""); made.isNew {
			w.Header().Set(pauseNewHeader, "true")
		}
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// resumeRun answers POST RouteResume.
func (h *Harness) resumeRun(w http.ResponseWriter, r *http.Request) {
	if h.heldRemotely(w, r) {
		return
	}
	resume := h.resumeHere
	if h.servesDesk(r) {
		resume = h.resumeDesk
	}
	if err := resume(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// resumeHere lifts a person's pause of root in this Daemon.
func (h *Harness) resumeHere(ctx context.Context, root string) error {
	lifted, err := h.lift(ctx, personHold(root))
	if err == nil && !lifted {
		// A Run that no person paused goes on already; with none the answer says so.
		_, err = h.runner.PauseState(ctx, root)
	}
	return err
}

// pauseMade is what a request for a pause came to.
type pauseMade struct {
	// isNew says that the pause was not in force before and is now.
	isNew bool
	// renewed says that one under the same name was over and about to be lifted
	// because root itself went idle here, also when the request failed.
	renewed bool
}

// pause puts the pause name of root in force for owner, and asks every Run of
// root and of the helpers under it to stop at its next safe point. It waits for
// none of them. With root idle it holds the helpers at work alone, and it fails
// when there are none. One that fails is taken back when it was to be new.
func (h *Harness) pause(ctx context.Context, name, root, owner string) (pauseMade, error) {
	defer h.pauses.changing.lock(name)()
	return h.pauseLocked(ctx, name, root, owner)
}

// pauseLocked is pause for a caller that holds changing.
func (h *Harness) pauseLocked(ctx context.Context, name, root, owner string) (pauseMade, error) {
	if owner == "" {
		// [CONCURRENCY] keep Status.Paused quiet until pauseRuns succeeds, including on a forwarded remote root.
		releasePending := h.pauses.holdPending(name)
		defer releasePending()
	}
	// What a pause that was about to be lifted still holds, nil with none.
	left, _ := h.pauses.runsOf(name)
	made, err := h.openHold(name, root, owner)
	if err != nil {
		return pauseMade{}, err
	}
	renewed := made.isNew && left != nil
	// [CONCURRENCY] listed with root held: a helper that starts from here on finds that and joins, and one that started before is listed.
	h.addHeld(name, h.workingUnder(ctx, root)...)
	runs, held := h.pauses.runsOf(name)
	if !held {
		h.pauses.remove(name)
		_, err := h.runner.PauseState(ctx, root)
		return pauseMade{renewed: made.renewed}, orDefaultError(err, host.ErrNoRun)
	}
	defer h.pausesChanged()
	paused, err := h.pauseRuns(ctx, name, runs)
	switch {
	case err == nil:
		return made, nil
	case !made.isNew:
		return pauseMade{}, partlyRun(err)
	}
	maps.Copy(paused, left)
	err = h.undoPause(name, paused, err)
	if made.renewed {
		// [LIVENESS] the lift it came before is still to have its turn: that lets go of what is left, and tells the other Daemons.
		h.pauses.recloseRoot(name, root)
	} else if renewed {
		h.pauses.reclose(name, root)
	}
	return pauseMade{renewed: made.renewed}, err
}

// openHold puts a pause in force, which holds root when that is at work here, and
// reports whether it opened one and whether it took over a root-ended closing
// hold. One in force stays so, and one that was about to be lifted is in force
// anew. It fails when owner, the Agent that asks, is at work no more.
func (h *Harness) openHold(name, root, owner string) (made pauseMade, err error) {
	h.pauses.mu.Lock()
	defer h.pauses.mu.Unlock()
	// [LIVENESS] looked at under mu, so the end of the owner's work comes after and ends the pause, which nobody else would lift.
	if owner != "" && !h.isAdmitted(owner) {
		return pauseMade{}, host.ErrNoRun
	}
	now := h.pauses.holds[name]
	if now == nil {
		now = &hold{root: root, owner: owner, held: map[string]bool{}, closing: true}
		h.pauses.holds[name] = now
	}
	made = pauseMade{isNew: now.closing, renewed: now.closing && now.rootEnded}
	now.closing, now.rootEnded = false, false
	if h.isAdmitted(root) {
		now.held[root] = true
	}
	return made, nil
}

// pauseRuns holds each Run of runs, by Session, under the pause name, and
// returns those it held. It stops at the first that it cannot reach.
func (h *Harness) pauseRuns(ctx context.Context, name string, runs map[string]models.RunID) (map[string]models.RunID, error) {
	paused := make(map[string]models.RunID, len(runs))
	for id, run := range runs {
		_, err := h.runner.PauseSession(ctx, id, run, name)
		switch {
		case err == nil:
			paused[id] = run
		case !errors.Is(err, host.ErrNoRun):
			return paused, err
		}
	}
	return paused, nil
}

// undoPause takes back a pause that failed with cause after it held the Runs
// paused, and returns what its caller is told. The caller holds changing.
func (h *Harness) undoPause(name string, paused map[string]models.RunID, cause error) error {
	// [LIVENESS] the caller may be gone, which can be why the pause failed, and these Runs would then wait for good.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(h.ctx), pauseUndoTimeout)
	defer cancel()
	if h.resumeRuns(ctx, name, paused) != nil {
		// [LIVENESS] a Run that cannot be let go keeps the pause in force, so that asking for its resume reaches it.
		return partlyRun(cause)
	}
	h.pauses.remove(name)
	return cause
}

// partlyRun is err for a request that did some of what it was asked before it
// failed, so it does not say that nothing was done (models.NotRun).
func partlyRun(err error) error {
	failure, ok := errors.AsType[*models.RuntimeError](err)
	if !ok || !failure.NotRun {
		return err
	}
	partly := *failure
	partly.NotRun, partly.Cause = false, err
	return &partly
}

// noteStarted notes the Run of id that an Event says started once the Run before
// had ended, so that a pause reaches it before it comes to a model call.
func (h *Harness) noteStarted(id string, before, run models.RunID) {
	h.pauses.mu.Lock()
	defer h.pauses.mu.Unlock()
	last, known := h.pauses.begun[id]
	// [CONCURRENCY] Events are read late: that of an older Run does not take the place of the one that came to a model call since, and none is noted once leave forgot the Session, which would keep it.
	if h.isAdmitted(id) && (!known || last == before) {
		h.pauses.begun[id] = run
	}
}

// addHeld adds those of ids, which are helpers under its root, that are at work to
// a pause in force. It passes by one that is independent by now or about to be.
func (h *Harness) addHeld(name string, ids ...string) {
	h.pauses.mu.Lock()
	defer h.pauses.mu.Unlock()
	for _, id := range ids {
		// [LIVENESS] looked at under mu, so the end of its work comes after and takes it out: an idle Session that stays held would hold its next Run.
		if h.isAdmitted(id) && !h.pauses.detaching[id] && !h.isDetached(id) {
			h.pauses.holds[name].held[id] = true
		}
	}
}

// isDetached reports whether the Session is known here as one that was detached.
// [CONCURRENCY] addHeld asks with pauses.mu held, so that no detach ends between its two looks. The mu of the cache is a leaf and may be taken then, and Harness.mu is not held.
func (h *Harness) isDetached(id string) bool {
	f, ok := h.sessions.get(id)
	return ok && f.spawnMode == contract.SpawnModeDetach
}

// workingUnder lists the Sessions at work here that are root or a helper under it.
func (h *Harness) workingUnder(ctx context.Context, root string) []string {
	h.mu.Lock()
	ids := slices.Collect(maps.Keys(h.admissions))
	h.mu.Unlock()
	return slices.DeleteFunc(ids, func(id string) bool {
		// [LIMITATION] a helper whose line cannot be read now joins the pause at its next Turn (holdPreparer).
		line, _ := h.lineage(ctx, id)
		return !slices.Contains(line, root)
	})
}

// lineage is id, the Session it is a helper of, that one's, and so on. It ends
// at a Session that depends on none, such as one that is or is being detached, or
// that is gone. It fails, with the line so far, when one cannot be read.
func (h *Harness) lineage(ctx context.Context, id string) ([]string, error) {
	line := []string{id}
	for !h.pauses.isDetaching(id) {
		f, err := h.facts(ctx, id)
		if err != nil && !isNotFound(err) {
			return line, err
		}
		// [LIVENESS] a loop in stored metadata ends.
		if err != nil || f.parent == "" || !isHelperMode(f.spawnMode) || slices.Contains(line, f.parent) {
			return line, nil
		}
		id = f.parent
		line = append(line, id)
	}
	return line, nil
}
