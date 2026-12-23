package harness

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// deleteSession intercepts DELETE RuntimeRouteSession so dependent wait/notify
// helpers and schedules owned by id are aborted and removed before id itself,
// while independent detach peers stay untouched. Detached schedules of id stay
// too, with the MCP servers that are off for id now. An id that another live
// Instance writes is refused with nothing of it changed; one that starts a Run of
// id after that look has the runtime refuse the delete with its helpers gone.
func (h *Harness) deleteSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	// [OWNERSHIP] asked again here, since a forwarded request skips the look of whereItRuns and another Instance may have claimed id while this one waited for its turn.
	writer, held, err := h.writerElsewhere(r.Context(), id, nil)
	switch {
	case held:
		writeNotWriter(w, writer.address)
		return
	case err != nil:
		// [DATA-LOSS] who writes id is unknown, and what goes with it cannot be brought back.
		writeError(w, unknown(r.Context(), "who writes the session", err))
		return
	}
	helpers, err := h.helpersOf(r.Context(), id)
	if err != nil {
		// [DATA-LOSS] a helper that is not listed would stay behind, with references to what is deleted with id.
		writeError(w, unknown(r.Context(), "which helpers the session has", err))
		return
	}
	if h.orch.sched != nil {
		h.orch.sched.cancelForParent(id)
		// [DATA-LOSS] kept before id is deleted, from the store since another Daemon may have switched a server; a Session that cannot be read leaves its schedules the servers they have.
		if f, err := h.factsForMutation(r.Context(), id); err == nil {
			h.orch.sched.keepMCPOff(id, f.mcpOff)
		}
	}
	h.deleteHelpers(r.Context(), helpers)
	h.recovering(h.api).ServeHTTP(w, r)
}

// unknown is the answer to a request that changed nothing, since err kept the
// store from telling what it asked: a store_failure that says it was not run, as
// the runtime answers it. An err of another code, or of a caller that is gone, is
// returned as it is.
func unknown(ctx context.Context, what string, err error) error {
	if ctx.Err() != nil {
		return err
	}
	if typed, ok := errors.AsType[*models.RuntimeError](err); ok {
		if typed.Code != models.CodeStoreFailure || typed.NotRun {
			return err
		}
		// [CONTRACT] a store does not know what its failure kept from running, so a copy says it: the error is the store's, which may return it to others.
		marked := *typed
		marked.NotRun = true
		return &marked
	}
	failure := models.ErrorOf(models.CodeStoreFailure, "harness: the store does not tell "+what)
	failure.Cause, failure.NotRun = err, true
	return failure
}

// deleteHelpers deletes the Sessions helpers, each once its work is ended.
func (h *Harness) deleteHelpers(ctx context.Context, helpers []string) {
	for _, child := range helpers {
		if h.orch.sched != nil {
			h.orch.sched.cancelForParent(child)
		}
		h.endWork(ctx, child)
		// [DATA-LOSS] Remove by-reference helpers before parent deletion so no dangling spill/segment refs remain.
		// [LIMITATION] one that another Instance holds stays, and what it reads of its parent is gone.
		_ = h.runner.DeleteSession(ctx, child)
	}
}

// abortAgain is how long endWork waits before it aborts once more.
const abortAgain = 50 * time.Millisecond

// endWork aborts what is in flight of the Session here, and returns once it let
// go or ctx ended. A Run that follows the one it aborted is aborted too.
func (h *Harness) endWork(ctx context.Context, id string) {
	for {
		changed := h.ledger.untilChange(id)
		if changed == nil {
			return
		}
		var again <-chan time.Time
		if err := h.runner.AbortSession(ctx, id); err != nil {
			// [LIVENESS] the Runner does not know a Run that is only reserved here, so the abort misses one that is starting, which would do all of its work.
			again = time.After(abortAgain)
		}
		select {
		case <-changed:
		case <-again:
		case <-ctx.Done():
			return
		}
	}
}

// helpersOf lists the helpers that parentID spawned.
func (h *Harness) helpersOf(ctx context.Context, parentID string) ([]string, error) {
	var helpers []string
	for info, err := range h.allSessions(ctx) {
		if err != nil {
			return nil, err
		}
		if info.Metadata[contract.SessionParent] == parentID && isHelperMode(info.Metadata[contract.SessionSpawnMode]) {
			helpers = append(helpers, info.ID)
		}
	}
	return helpers, nil
}
