package harness

import (
	"context"
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
)

// isHumanStopped reports whether a person stopped the Session and wrote nothing
// to it since.
func (h *Harness) isHumanStopped(ctx context.Context, id string) (bool, error) {
	f, err := h.facts(ctx, id)
	return f.humanStopped, err
}

// abortSession wraps RuntimeRouteAbort to record explicit human Stop authority.
func (h *Harness) abortSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if h.isAdmitted(id) {
		// [LIVENESS] The Run that would reply ends here, so its askers do not sit out the timeout.
		h.orch.waits.abandon(id, "that session was stopped by the user")
		// [CONTRACT] Record human stop before aborting so RunEnded reconciliation cannot auto-wake the Session.
		h.keep(id, map[string]string{contract.SessionHumanStopped: metadataTrue})
	}
	h.recovering(h.api).ServeHTTP(w, r)
}

// personWrote lets a Session act on its own again, and those that go with it, as
// a person writes to it. One that was detached is then a conversation of the
// person's, and may spawn as such. A stop is taken back later: by the Run that
// the message starts (runUpdate), or once the message is in the queue.
func (h *Harness) personWrote(ctx context.Context, id string) {
	f, err := h.facts(ctx, id)
	h.orch.resetAutoActivity(id, func(other string) bool {
		peer, peerErr := h.facts(ctx, other)
		return err == nil && peerErr == nil && sameCollabGroup(f.collabGroup, peer.collabGroup)
	})
	if err == nil && f.spawnMode == contract.SpawnModeDetach && f.spawnDepth > 0 {
		h.keep(id, map[string]string{contract.SessionSpawnDepth: ""})
	}
}
