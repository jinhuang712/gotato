package harness

import (
	"net/http"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// localDelete tracks active HTTP DELETE calls and their pending watcher
// SessionDeleted events for one Session ID so EventsSkipped never drops
// suppression for an in-flight delete.
type localDelete struct {
	active  int
	pending int
}

// deleting serializes local HTTP session deletion cleanup with explicit ID
// recreation so delayed watcher events never destroy a replacement Session.
func (h *Harness) deleting(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if id == "" {
			next.ServeHTTP(w, r)
			return
		}
		// [CONCURRENCY] a Client sees run_ended before the Run's admission is released, so a delete sent then waits and is not refused.
		if err := h.waitForEnding(r.Context(), id); err != nil {
			writeError(w, err)
			return
		}
		if h.serveLocalDelete(w, r, id, next) {
			h.scheduleSweeps()
			h.hub.send(contract.NoticeSessions)
		}
	})
}

func (h *Harness) serveLocalDelete(w http.ResponseWriter, r *http.Request, id string, next http.Handler) bool {
	defer h.sessionLife.lock(id)()
	// [CONCURRENCY] a request canceled while it waited for the last Run or for this lock changes no schedule and deletes nothing.
	if err := r.Context().Err(); err != nil {
		writeError(w, err)
		return false
	}
	if h.isAdmitted(id) || h.isRunning(id) {
		writeError(w, host.ErrBusy)
		return false
	}
	h.beginLocalDelete(id)
	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	next.ServeHTTP(rec, r)
	if rec.status >= http.StatusOK && rec.status < http.StatusMultipleChoices {
		h.cleanupDeletedLocal(id)
		h.finishLocalDelete(id)
		return true
	}
	h.cancelLocalDelete(id)
	return false
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (h *Harness) beginLocalDelete(id string) {
	h.mu.Lock()
	d := h.deletedLocal[id]
	d.active++
	d.pending++
	h.deletedLocal[id] = d
	h.mu.Unlock()
}

func (h *Harness) finishLocalDelete(id string) {
	h.mu.Lock()
	d := h.deletedLocal[id]
	if d.active > 0 {
		d.active--
	}
	if d.active == 0 && d.pending == 0 {
		delete(h.deletedLocal, id)
	} else {
		h.deletedLocal[id] = d
	}
	h.mu.Unlock()
}

func (h *Harness) cancelLocalDelete(id string) {
	h.mu.Lock()
	d := h.deletedLocal[id]
	if d.active > 0 {
		d.active--
	}
	if d.pending > 0 {
		d.pending--
	}
	if d.active == 0 && d.pending == 0 {
		delete(h.deletedLocal, id)
	} else {
		h.deletedLocal[id] = d
	}
	h.mu.Unlock()
}

func (h *Harness) cleanupDeletedLocal(id string) {
	h.forget(id)
	h.orch.forget(id)
	if h.cfg.Forget != nil {
		h.cfg.Forget(models.SessionID(id))
	}
	h.letters.Go(func() { h.stopTasksOf(h.ctx, id) })
}

func (h *Harness) deletionAlreadyHandledOrSuperseded(id string, deletedAt time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if d := h.deletedLocal[id]; d.pending > 0 {
		d.pending--
		if d.active == 0 && d.pending == 0 {
			delete(h.deletedLocal, id)
		} else {
			h.deletedLocal[id] = d
		}
		return true
	}
	if f := h.sessions[id]; f != nil && !f.createdAt.IsZero() && !deletedAt.IsZero() && !f.createdAt.Before(deletedAt) {
		return true
	}
	return false
}

func (h *Harness) scheduleSweeps() {
	h.fileSweeper.trigger(&h.letters, func() { h.sweepFiles(h.ctx) })
	if h.cfg.SweepScratch != nil {
		h.scratchSweeper.trigger(&h.letters, func() { h.sweepScratch(h.ctx) })
	}
}
