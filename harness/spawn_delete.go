package harness

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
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
	writer, held, err := h.activeWriterStatus(r.Context(), id, nil)
	switch {
	case held:
		writeNotWriter(w, writer.address)
		return
	case err != nil && !isNotFound(err):
		// [DATA-LOSS] who writes id is unknown, and what goes with it cannot be brought back.
		writeError(w, writerUnknown(r.Context(), err))
		return
	}
	if h.orch.sched != nil {
		h.orch.sched.cancelForParent(id)
		// [DATA-LOSS] kept before id is deleted, from the store since another Daemon may have switched a server; a Session that cannot be read leaves its schedules the servers they have.
		if f, err := h.factsForMutation(r.Context(), id); err == nil {
			h.orch.sched.keepMCPOff(id, f.mcpOff)
		}
	}
	h.deleteDependentHelpers(r.Context(), id)
	h.recovering(h.api).ServeHTTP(w, r)
}

// writerUnknown is the answer to a request that changed nothing, since err kept
// the store from telling who writes its Session: a store_failure that says it was
// not run, as the runtime answers it. An err of another code, or of a caller that
// is gone, is returned as it is.
func writerUnknown(ctx context.Context, err error) error {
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
	failure := models.ErrorOf(models.CodeStoreFailure, "harness: the store does not tell who writes the session")
	failure.Cause, failure.NotRun = err, true
	return failure
}

func (h *Harness) deleteDependentHelpers(ctx context.Context, parentID string) {
	for _, child := range h.listHelpersOf(ctx, parentID) {
		if h.orch.sched != nil {
			h.orch.sched.cancelForParent(child)
		}
		h.endWork(ctx, child)
		// [DATA-LOSS] Remove by-reference helpers before parent deletion so no dangling spill/segment refs remain.
		_ = h.runner.DeleteSession(ctx, child)
	}
}

// abortAgain is how long endWork waits before it aborts once more.
const abortAgain = 50 * time.Millisecond

// endWork aborts the Run of the Session in flight here, and returns once that
// ended or ctx did.
func (h *Harness) endWork(ctx context.Context, id string) {
	for {
		err := h.runner.AbortSession(ctx, id)
		ended := h.ledger.endOf(id)
		if ended == nil {
			return
		}
		var again <-chan time.Time
		if err != nil {
			// [LIVENESS] the Runner does not know a Run that is only reserved here, so the abort misses one that is starting, which would do all of its work.
			again = time.After(abortAgain)
		}
		select {
		case <-ended:
			return
		case <-again:
		case <-ctx.Done():
			return
		}
	}
}

func (h *Harness) listHelpersOf(ctx context.Context, parentID string) []string {
	var helpers []string
	h.forEachSession(ctx, func(info record.Info) {
		if info.Metadata[contract.SessionParent] == parentID && isHelperMode(info.Metadata[contract.SessionSpawnMode]) {
			helpers = append(helpers, info.ID)
		}
	})
	return helpers
}
