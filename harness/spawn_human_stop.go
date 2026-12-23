package harness

import (
	"context"
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
)

func (o *orchState) markHumanStopped(id string) {
	o.mu.Lock()
	o.humanStopped[id] = true
	o.mu.Unlock()
}

func (o *orchState) clearHumanStopped(id string) bool {
	o.mu.Lock()
	was := o.humanStopped[id]
	delete(o.humanStopped, id)
	o.mu.Unlock()
	return was
}

func (o *orchState) isHumanStoppedMem(id string) bool {
	o.mu.Lock()
	stopped := o.humanStopped[id]
	o.mu.Unlock()
	return stopped
}

// isHumanStopped reports whether a person stopped the Session and wrote nothing
// to it since.
func (h *Harness) isHumanStopped(ctx context.Context, id string) (bool, error) {
	if h.orch.isHumanStoppedMem(id) {
		return true, nil
	}
	f, err := h.facts(ctx, id)
	return f.humanStopped, err
}

// abortSession wraps RuntimeRouteAbort to record explicit human Stop authority.
func (h *Harness) abortSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id != "" && (h.isRunning(id) || h.isAdmitted(id)) {
		// [CONTRACT] Record human stop before aborting so RunEnded reconciliation cannot auto-wake the Session.
		h.orch.markHumanStopped(id)
		// [LIVENESS] The Run that would reply ends here, so its askers do not sit out the timeout.
		h.orch.waits.abandon(id, "that session was stopped by the user")
		h.sessions.update(id, func(f *facts) { f.humanStopped = true })
		_ = h.runner.SetMetadata(r.Context(), id, map[string]string{contract.SessionHumanStopped: "true"})
	}
	h.recovering(h.api).ServeHTTP(w, r)
}

// clearHumanTurnState resets human_stopped marks and detached spawn depth
// whenever a human directly drives a Session, and the autonomous-activity
// budgets of its whole collaboration group.
func (h *Harness) clearHumanTurnState(ctx context.Context, id string) {
	f, err := h.facts(ctx, id)
	h.orch.resetAutoActivity(id, func(other string) bool {
		peer, peerErr := h.facts(ctx, other)
		return err == nil && peerErr == nil && sameCollabGroup(f.collabGroup, peer.collabGroup)
	})
	wasStopped := h.orch.clearHumanStopped(id) || h.resetCachedHumanTurn(id)
	if err != nil {
		return
	}
	f.humanStopped = f.humanStopped || wasStopped
	update := humanTurnMetadataReset(f)
	if len(update) > 0 {
		// [DATA-LOSS] Clear persisted stop and depth marks so restarts respect human resumption.
		_ = h.runner.SetMetadata(ctx, id, update)
	}
}

func (h *Harness) resetCachedHumanTurn(id string) (wasStopped bool) {
	h.sessions.update(id, func(cached *facts) {
		wasStopped = cached.humanStopped
		cached.humanStopped = false
		if cached.spawnMode == contract.SpawnModeDetach && cached.spawnDepth > 0 {
			cached.spawnDepth = 0
		}
	})
	return wasStopped
}

func humanTurnMetadataReset(f facts) map[string]string {
	update := map[string]string{}
	if f.humanStopped {
		update[contract.SessionHumanStopped] = ""
	}
	if f.spawnMode == contract.SpawnModeDetach && f.spawnDepth > 0 {
		update[contract.SessionSpawnDepth] = ""
	}
	return update
}
