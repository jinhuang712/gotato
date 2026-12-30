package harness

import (
	"bytes"
	"context"
	"errors"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// deleteSession answers DELETE RuntimeRouteSession in place of the runtime, which
// knows nothing of what depends on id: its wait and notify helpers and its notify
// schedules go with it, while independent detach peers stay untouched. Detached
// schedules of id stay too, with the MCP servers that are off for id now.
//
// All that may refuse the delete is asked first, and what depends on id goes once
// the runtime deleted id, before the Client hears of it. A delete that is refused,
// that fails, or that finds no id leaves it as it is.
func (h *Harness) deleteSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if named := strings.TrimSpace(r.Header.Get(httpapi.SessionIDHeader)); named != "" && named != id {
		// [DATA-LOSS] the runtime refuses it, so nothing is prepared for a delete that is meant for another Session.
		h.api.ServeHTTP(w, r)
		return
	}
	// [OWNERSHIP] asked again here, since a forwarded request skips the look of whereItRuns and another Instance may have claimed id while this one waited for its turn.
	writer, held, err := h.writerElsewhere(r.Context(), id)
	switch {
	case held:
		writeNotWriter(w, writer.address)
		return
	case err != nil:
		// [DATA-LOSS] who writes id is unknown, and what goes with it cannot be brought back.
		WriteError(w, unknown(r.Context(), "who writes the session", err))
		return
	}
	helpers, err := h.helpersOf(r.Context(), id)
	if err != nil {
		// [DATA-LOSS] a helper that is not listed would stay behind, with references to what is deleted with id.
		WriteError(w, unknown(r.Context(), "which helpers the session has", err))
		return
	}
	elsewhere, err := h.beforeDelete(r.Context(), id, helpers)
	if err != nil {
		WriteError(w, err)
		return
	}
	// [DATA-LOSS] a Client that reads the answer may end this process, so it is held until all that goes with id is gone.
	answer := &heldAnswer{header: http.Header{}, status: http.StatusOK}
	h.recovering(h.api).ServeHTTP(answer, r)
	if answer.status/100 == 2 {
		h.deleteDependents(r, id, helpers, elsewhere)
	}
	answer.give(w)
}

// beforeDelete refuses the delete of the Session id when one of its helpers could
// not be deleted with it, and gives its detached schedules what they are to have
// once id is gone. It names the helpers that another Instance has. For an id that
// is not there it does nothing, since the runtime refuses that delete.
func (h *Harness) beforeDelete(ctx context.Context, id string, helpers []string) (elsewhere map[string]bool, err error) {
	// It is read from the store, since another Daemon may have switched a server.
	f, err := h.factsNow(ctx, id)
	switch {
	case isNotFound(err):
		return nil, nil
	case err != nil:
		return nil, unknown(ctx, "which servers are off", err)
	}
	elsewhere, look := map[string]bool{}, h.newInstanceLook()
	for _, helper := range helpers {
		// [OWNERSHIP] a helper at work where nothing may be sent to would go on for a Session that is gone, and read what was deleted with it.
		to, err := h.helperPlace(ctx, helper, look)
		if err != nil {
			return nil, err
		}
		elsewhere[helper] = !to.isHere()
	}
	// [DATA-LOSS] kept before id is deleted, or a schedule that fires then has the servers on again. Nobody reads it while id is there, so a delete that is refused after it changed nothing.
	err = h.sched.keepMCPOff(id, f.mcpOff)
	switch {
	case err != nil && len(f.mcpOff) > 0:
		return nil, unknown(ctx, "its schedules which servers are off", err)
	case err != nil:
		// No server can come on again by it, so schedules that cannot be read keep nobody from a delete.
		log.Printf("harness: the schedules of the session %s, which is deleted with no server off, are left as they are: %v", id, err)
	}
	return elsewhere, nil
}

// heldAnswer keeps an answer until give sends it.
type heldAnswer struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (a *heldAnswer) Header() http.Header         { return a.header }
func (a *heldAnswer) WriteHeader(code int)        { a.status = code }
func (a *heldAnswer) Write(b []byte) (int, error) { return a.body.Write(b) }

func (a *heldAnswer) give(w http.ResponseWriter) {
	maps.Copy(w.Header(), a.header)
	w.WriteHeader(a.status)
	_, _ = a.body.WriteTo(w)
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
		if typed.Code != models.CodeStoreFailure {
			return err
		}
		return notRun(err)
	}
	failure := models.ErrorOf(models.CodeStoreFailure, "the store does not tell "+what)
	failure.Cause, failure.NotRun = err, true
	return failure
}

// deleteDependents deletes what depends on the Session id, which the request r
// just deleted: its notify schedules, and its helpers, those known from before and
// any that came since, each once its work is ended. One that somebody else holds is
// tried again. What cannot be deleted in time stays, and the log says so.
func (h *Harness) deleteDependents(r *http.Request, id string, helpers []string, elsewhere map[string]bool) {
	// [LIVENESS] a Client that goes away does not leave helpers behind, and one that waits is not held by work that does not end.
	ctx, cancel := detached(r.Context())
	defer cancel()
	h.sched.cancelForParent(id)
	// [CONCURRENCY] a schedule that fired meanwhile may have made one more. One that fires from now on finds id gone (launchScheduled).
	late, err := h.helpersOf(ctx, id)
	if err != nil {
		log.Printf("harness: the helpers of the deleted session %s are not all known: %v", id, err)
	}
	var ending sync.WaitGroup
	for _, helper := range slices.Compact(slices.Sorted(slices.Values(append(late, helpers...)))) {
		remove := func() error { return h.deleteHelper(ctx, r.Header, id, helper) }
		finish := func(err error) {
			err = retryHeldHelper(ctx, err, remove)
			if err != nil && !isNotFound(err) {
				log.Printf("harness: the helper %s of the deleted session %s stays: %v", helper, id, err)
			}
		}
		if away, known := elsewhere[helper]; away || !known || h.isAdmitted(helper) {
			// [LIVENESS] beside the others, so one that clings to its work does not take their time.
			ending.Go(func() { finish(remove()) })
			continue
		}
		if err := remove(); err != nil {
			// [LIVENESS] beside the others too, as it may be held until ctx ends.
			ending.Go(func() { finish(err) })
		}
	}
	ending.Wait()
}

// retryHeldHelper retries a refused deletion while the original deadline holds.
func retryHeldHelper(ctx context.Context, err error, remove func() error) error {
	// [DATA-LOSS] only retry an explicit refusal. A lost reply may mean the helper was already deleted.
	for models.NotRun(err) && (models.IsCode(err, host.CodeNotWriter) || models.IsCode(err, models.CodeBusy)) {
		if waitErr := sleep(ctx, helperEndPoll); waitErr != nil {
			return waitErr
		}
		err = remove()
	}
	return err
}

// deleteHelper ends the work of a helper of the deleted Session parent and deletes
// it, wherever it runs. from is the header of the Client's request.
func (h *Harness) deleteHelper(ctx context.Context, from http.Header, parent, helper string) error {
	for {
		// [OWNERSHIP] another Daemon may have detached it since it was listed. With parent gone nobody detaches it any more.
		if still, err := h.isStillHelperOf(ctx, parent, helper); err != nil || !still {
			return err
		}
		if !h.isAdmitted(helper) {
			break
		}
		h.endWork(ctx, helper)
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	err := h.runner.DeleteSession(ctx, helper)
	removed := err == nil
	if models.IsCode(err, host.CodeNotWriter) {
		removed, err = h.deleteElsewhere(ctx, from, parent, helper)
	}
	if removed {
		h.sched.cancelForParent(helper)
	}
	return err
}

// isStillHelperOf reports whether the store has id as a helper of parent now.
func (h *Harness) isStillHelperOf(ctx context.Context, parent, id string) (bool, error) {
	rec, err := h.openRecord(ctx, id)
	if err != nil {
		return false, err
	}
	return readMetadata(rec.Metadata()).isHelperOf(parent), nil
}

// endWork stops what is in flight of the Session here, and returns once it let
// go or ctx ended. A Run that follows the one it stopped is stopped too.
func (h *Harness) endWork(ctx context.Context, id string) {
	for {
		changed := h.sessions.untilChange(id)
		if changed == nil {
			return
		}
		// One that cannot be stopped is ending, or goes on until it ends by itself.
		_ = h.stopWork(ctx, id, errDeletedAtStart)
		select {
		case <-changed:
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
		// One that comes twice may have been detached since.
		helpers = slices.DeleteFunc(helpers, func(id string) bool { return id == info.ID })
		if readMetadata(info.Metadata).isHelperOf(parentID) {
			helpers = append(helpers, info.ID)
		}
	}
	return helpers, nil
}
