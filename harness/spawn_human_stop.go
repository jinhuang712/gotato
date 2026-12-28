package harness

import (
	"context"
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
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
// knows no Run that is only reserved here, and records the person's stop.
func (h *Harness) abortSession(w http.ResponseWriter, r *http.Request) {
	id, refused := r.PathValue("id"), false
	defer h.sessions.beginAbort(id)()
	if h.isAdmitted(id) {
		// [LIVENESS] The Run that would reply ends here, so its askers do not sit out the timeout.
		h.waits.abandon(id, "that session was stopped by the user")
		// [CONTRACT] Record human stop before aborting so RunEnded reconciliation cannot auto-wake the Session.
		stop := map[string]string{contract.SessionHumanStopped: metadataTrue}
		h.sessions.note(id, stop)
		// [CONCURRENCY] a Run that is only reserved is refused before the stop is stored, or it could start after that and store that the last stop is over.
		refused = h.sessions.noteStop(id, errStoppedAtStart)
		h.flushPending(id, stop)
	}
	h.settle(r.Context(), id)
	if !refused {
		if err := h.stopWork(r.Context(), id, errStoppedAtStart); err != nil {
			WriteError(w, err)
			return
		}
	}
	WriteJSON(w, http.StatusAccepted, map[string]string{"session_id": id, "status": "abort_requested"})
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
