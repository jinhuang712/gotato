package harness

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// isHumanStopped reports whether a person stopped the Session and wrote nothing
// to it since. It asks the store, as whoever starts a Session without its person
// does: the stop may have been made in another Daemon.
func (h *Harness) isHumanStopped(ctx context.Context, id string) (bool, error) {
	f, err := h.factsNow(ctx, id)
	if err == nil && f.humanStopped {
		// [LIVENESS] the person's Run stores that it takes the stop back, and may end before that is noted here (admitted): a report withheld then would wait for one more Run.
		f, err = h.readFacts(ctx, id)
	}
	return f.humanStopped, err
}

// abortSession answers POST RuntimeRouteAbort in place of the runtime, which
// knows no Run that is only reserved here, and records the person's stop. It
// answers a success only once the store has the stop. One that the store did not
// take ends the work all the same and holds here, and the person may repeat it
// with no Run left to end, until something they write takes it back.
func (h *Harness) abortSession(w http.ResponseWriter, r *http.Request) {
	id, refused := r.PathValue("id"), false
	defer h.sessions.beginAbort(id)()
	// [CONCURRENCY] asked once no Run can be reserved any more, so what the person wrote since the last stop has taken that back.
	owed := h.sessions.owesStop(id)
	noted := owed || h.isAdmitted(id)
	var unstored, err error
	if noted {
		// [LIVENESS] The Run that would reply ends here, so its askers do not sit out the timeout.
		h.waits.abandon(id, "that session was stopped by the user")
		// [CONTRACT] Record human stop before aborting so RunEnded reconciliation cannot auto-wake the Session.
		stop := map[string]string{contract.SessionHumanStopped: metadataTrue}
		h.sessions.note(id, stop)
		// [CONCURRENCY] a Run that is only reserved is refused before the stop is stored, or it could start after that and store that the last stop is over.
		refused = h.sessions.noteStop(id, errStoppedAtStart)
		unstored = h.flushPending(id, stop)
	}
	h.settle(r.Context(), id)
	if !refused {
		// [LIVENESS] a Client that went away while the stop was stored does not leave the Run going.
		ctx, cancel := detached(r.Context())
		defer cancel()
		err = h.stopWork(ctx, id, errStoppedAtStart)
	}
	if owed && isNotFound(unstored) && isNotFound(err) && !h.isAdmitted(id) {
		// [OWNERSHIP] both the write and the stop found the Session gone, so its pending stop must not reach a later Session with this ID.
		h.sessions.forget(id)
	}
	if failure := stopFailure(unstored, err, noted); failure != nil {
		WriteError(w, failure)
		return
	}
	WriteJSON(w, http.StatusAccepted, map[string]string{"session_id": id, "status": "abort_requested"})
}

// abortRun answers POST RouteAbortRun by stopping only the named Run {run}
// atomically at the Runner, never stopping a follow-on or later Run.
func (h *Harness) abortRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	expectedRun := models.RunID(r.PathValue("run"))
	if expectedRun == "" {
		WriteError(w, host.ErrNoRun)
		return
	}
	defer h.sessions.beginAbort(id)()
	if err := h.abortExpectedRun(r.Context(), id, expectedRun); err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusAccepted, map[string]string{"session_id": id, "status": "abort_requested"})
}

// abortExpectedRun atomically stops only expectedRun at the Runner via
// host.AbortRun before recording a human stop, so a queued follow-on Run that
// replaced expectedRun on the same admission is never stopped or marked stopped.
func (h *Harness) abortExpectedRun(ctx context.Context, id string, expectedRun models.RunID) error {
	stopCtx, cancel := detached(ctx)
	defer cancel()
	if err := h.runner.AbortSession(stopCtx, id, host.AbortRun(expectedRun)); err != nil {
		return err
	}
	h.waits.abandon(id, "that session was stopped by the user")
	stop := map[string]string{contract.SessionHumanStopped: metadataTrue}
	h.sessions.note(id, stop)
	unstored := h.flushPending(id, stop)
	h.settle(ctx, id)
	if unstored != nil {
		return stopNotStored(unstored)
	}
	return nil
}

// stopFailure tells the Client what failed. A repeated stop can finish storing
// the earlier one even when the Run has already ended.
func stopFailure(unstored, err error, noted bool) error {
	noRun := errors.Is(err, host.ErrNoRun)
	switch {
	case unstored != nil && (err == nil || noRun), noted && models.IsCode(err, models.CodeStoreFailure):
		return stopNotStored(errors.Join(unstored, err))
	// [CONCURRENCY] a concurrent stop can end the Run while this stop is being stored.
	case noted && noRun:
		return nil
	default:
		return err
	}
}

// stopNotStored is the answer to a stop that the store did not take, for cause.
func stopNotStored(cause error) error {
	failure := models.ErrorOf(models.CodeStoreFailure, "the store failed as the stop was made, which is to be repeated")
	failure.Retryable = true
	// [FAILURE-CLASS] the cause is told as text: its own marks, such as not_run, would say that nothing was stopped.
	return fmt.Errorf("%w: %s", failure, cause.Error())
}

// personWrote lets a Session act on its own again, and those that go with it, as
// a person writes to it. One that was detached is then a conversation of the
// person's, and may spawn as such. A stop is taken back later: by the Run that
// the message starts (runUpdate), or once the message is in the queue.
func (h *Harness) personWrote(ctx context.Context, id string) {
	h.sessions.wroteTo(id)
	f, err := h.facts(ctx, id)
	if err != nil {
		// The Run that the message starts, or its queue, says why.
		return
	}
	for _, other := range h.sessions.activeAlone() {
		if peer, err := h.facts(ctx, other); err == nil && sameCollabGroup(f.collabGroup, peer.collabGroup) {
			h.sessions.forgiveActs(other)
		}
	}
	if f.spawnMode == contract.SpawnModeDetach && f.spawnDepth > 0 {
		h.keep(id, map[string]string{contract.SessionSpawnDepth: ""})
	}
}
