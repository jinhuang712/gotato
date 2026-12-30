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
	d.active--
	l.putLocked(id, d)
}

// cancel ends a DELETE that was refused, which brings no event.
func (l *localDeletes) cancel(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	d := l.byID[id]
	d.active--
	// [CONCURRENCY] the event of a deletion past the route may have come meanwhile and been taken for this one's.
	d.pending = max(d.pending-1, 0)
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

// deleting serves a DELETE of a Session with next, and cleans up after it. It
// keeps a Session from being made under the ID until both are over.
func (h *Harness) deleting(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		// [CONCURRENCY] a Client sees run_ended before the Run's admission is released, so a delete sent then waits and is not refused.
		if err := h.waitForEnding(r.Context(), id); err != nil {
			WriteError(w, err)
			return
		}
		defer h.sessionLife.Lock(id)()
		// [CONCURRENCY] a request canceled while it waited for the last Run or for this lock changes no schedule and deletes nothing.
		if err := r.Context().Err(); err != nil {
			WriteError(w, err)
			return
		}
		if h.isAdmitted(id) {
			WriteError(w, host.ErrBusy)
			return
		}
		h.localDeletes.begin(id)
		answer := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next(answer, r)
		if answer.status/100 != 2 {
			h.localDeletes.cancel(id)
			return
		}
		h.cleanUpDeleted(id)
		h.localDeletes.finish(id)
	}
}

// statusRecorder keeps the status of the answer that goes through it.
type statusRecorder struct {
	http.ResponseWriter

	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// cleanUpDeleted drops what is left of a Session that was deleted here, and tells
// the Clients. It waits for Config.Forget. The caller holds sessionLife.
func (h *Harness) cleanUpDeleted(id string) {
	h.dropDeleted(id)
	h.letters.Go(func() { h.stopTasksOf(h.ctx, id) })
	h.scheduleSweeps()
	h.hub.send(contract.NoticeSessions)
}

// forgetDeleted drops what is kept here of a Session that was deleted elsewhere,
// at asked or later, and the schedules that report to it, which another Instance
// may keep apart. Who deleted it stops its tasks and sweeps its folders.
func (h *Harness) forgetDeleted(id string, asked time.Time) {
	defer h.sessionLife.Lock(id)()
	if !h.isMadeAnew(id, asked) {
		h.dropDeleted(id)
		h.sched.cancelForParent(id)
	}
}

// dropDeleted drops what this process keeps for a Session that is gone, and has
// those that wait for it wait no longer. The caller holds sessionLife.
func (h *Harness) dropDeleted(id string) {
	h.sessions.forget(id)
	h.reports.forget(id)
	h.labels.forget(id)
	h.waits.abandon(id, "that session was deleted")
	h.cfg.Registry.Forget(models.SessionID(id))
	if h.cfg.Forget != nil {
		h.cfg.Forget(models.SessionID(id))
	}
}

// isMadeAnew reports whether a Session was made here under the ID since the one
// deleted at deletedAt.
func (h *Harness) isMadeAnew(id string, deletedAt time.Time) bool {
	f, ok := h.sessions.factsOf(id)
	return ok && !f.createdAt.IsZero() && !deletedAt.IsZero() && !f.createdAt.Before(deletedAt)
}
