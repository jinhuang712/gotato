package harness

import (
	"maps"
	"net/http"
	"sync"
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

// localDeletes holds the localDelete of each Session ID that has one.
// [CONCURRENCY] mu is a leaf: no other lock is taken and nothing is called while it is held.
type localDeletes struct {
	mu   sync.Mutex
	byID map[string]localDelete
}

func newLocalDeletes() localDeletes {
	return localDeletes{byID: map[string]localDelete{}}
}

// begin counts a DELETE of the Session that is about to be served, and the
// SessionDeleted event it will bring.
func (l *localDeletes) begin(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	d := l.byID[id]
	d.active++
	d.pending++
	l.putLocked(id, d)
}

// finish ends a DELETE that deleted the Session. Its event may still come.
func (l *localDeletes) finish(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	d := l.byID[id]
	d.active = max(d.active-1, 0)
	l.putLocked(id, d)
}

// cancel ends a DELETE that was refused, which brings no event.
func (l *localDeletes) cancel(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	d := l.byID[id]
	d.active, d.pending = max(d.active-1, 0), max(d.pending-1, 0)
	l.putLocked(id, d)
}

// takeEvent reports whether a SessionDeleted event of the Session is that of a
// local DELETE, and counts it as seen.
func (l *localDeletes) takeEvent(id string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	d := l.byID[id]
	if d.pending == 0 {
		return false
	}
	d.pending--
	l.putLocked(id, d)
	return true
}

// dropFinished stops waiting for the events of the DELETEs that are over, once
// the watch skipped events and theirs may be among them.
func (l *localDeletes) dropFinished() {
	l.mu.Lock()
	defer l.mu.Unlock()
	maps.DeleteFunc(l.byID, func(_ string, d localDelete) bool { return d.active == 0 })
}

// putLocked keeps d for the Session, or nothing once d counts nothing. The
// caller holds mu.
func (l *localDeletes) putLocked(id string, d localDelete) {
	if d == (localDelete{}) {
		delete(l.byID, id)
		return
	}
	l.byID[id] = d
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
	h.localDeletes.begin(id)
	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	next.ServeHTTP(rec, r)
	if rec.status >= http.StatusOK && rec.status < http.StatusMultipleChoices {
		h.cleanupDeletedLocal(id)
		h.localDeletes.finish(id)
		return true
	}
	h.localDeletes.cancel(id)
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

func (h *Harness) cleanupDeletedLocal(id string) {
	h.forget(id)
	h.orch.forget(id)
	if h.cfg.Forget != nil {
		h.cfg.Forget(models.SessionID(id))
	}
	h.letters.Go(func() { h.stopTasksOf(h.ctx, id) })
}

func (h *Harness) deletionAlreadyHandledOrSuperseded(id string, deletedAt time.Time) bool {
	if h.localDeletes.takeEvent(id) {
		return true
	}
	h.mu.Lock()
	defer h.mu.Unlock()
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
