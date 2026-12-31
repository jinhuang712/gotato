package harness

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/keylock"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
)

// recoverRetry is how often the Harness looks again at a Session whose
// last holder still counts as alive.
const recoverRetry = time.Second

// settler lets one caller settle a Session at a time, and runs the background
// work that Close waits for.
// [CONCURRENCY] Harness.settle holds sessions of one Session across the store I/O. The order is sessionLife, sessions, Harness.storing, sessionBook.mu, and nobody takes one with a later one held.
type settler struct {
	sessions keylock.Locks
	// background counts the settle retries, the look at the other Daemons and
	// the first sweep of the Scratchpads.
	background sync.WaitGroup
}

// recovering serves next after settling the Session the path names, so a
// Client that reads or runs it sees it settled.
func (h *Harness) recovering(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := r.PathValue("id"); id != "" {
			h.settle(r.Context(), id)
		}
		next.ServeHTTP(w, r)
	})
}

// settle settles the Session once, and again after it ran, here or in another
// Daemon: a Run that a stopped Daemon left running is ended as interrupted, and
// a message it left in the queue is dropped. The runtime answers a tool call
// that Run left without a result: the next writer of the Session stores the
// answer, and the model decides what to do. A Session whose last holder still
// counts as alive is settled once that holder lapses.
func (h *Harness) settle(ctx context.Context, id string) {
	if h.isSettled(id) || h.isAdmitted(id) {
		return
	}
	defer h.settler.sessions.Lock(id)()
	if h.isSettled(id) || h.isAdmitted(id) {
		return
	}
	done, err := h.settleNow(ctx, id)
	switch {
	case err != nil:
		// [FAILURE-CLASS] a Session that cannot be read now is settled on a later read.
		return
	case done:
		if !h.shared {
			h.sessions.noteSettled(id)
		}
	default:
		h.settler.background.Go(func() { h.settleAlone(id) })
	}
}

// isSettled reports whether the Session needs no settling. With other Instances
// on the Store none is ever remembered as settled: any may have run it since.
func (h *Harness) isSettled(id string) bool {
	return !h.shared && h.sessions.isSettled(id)
}

// settleAlone settles the Session with nobody asking: at once, or else as soon as
// its last holder lapses, this Daemon has a name to write with and the store
// answers. It stops with the Harness, and does nothing when another call waits
// for the Session already.
func (h *Harness) settleAlone(id string) {
	if !h.sessions.beginWait(id) {
		return
	}
	ticker := time.NewTicker(recoverRetry)
	defer ticker.Stop()
	for !h.settleStep(id) {
		select {
		case <-h.ctx.Done():
			h.sessions.endWait(id)
			return
		case <-ticker.C:
		}
	}
}

// settleStep tries once more to settle a waiting Session, and reports whether
// the wait is over.
func (h *Harness) settleStep(id string) bool {
	defer h.settler.sessions.Lock(id)()
	done, err := h.settleNow(h.ctx, id)
	if !done && !errors.Is(err, record.ErrNotFound) {
		return false
	}
	if done && !h.shared {
		h.sessions.noteSettled(id)
	}
	h.sessions.endWait(id)
	if done {
		h.work.Go(func() { h.settledAtLast(id) })
	}
	return true
}

// settleNow settles the Session if it needs it. It reports false, with no
// error, when that is for later: the holder of a Session in use still counts as
// alive, or this Daemon cannot write now, as in the moment before it takes a new
// name.
func (h *Harness) settleNow(ctx context.Context, id string) (bool, error) {
	settled, err := h.runner.Settle(ctx, id)
	switch {
	case models.IsCode(err, host.CodeNotWriter), models.IsCode(err, models.CodeConflict):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("harness: settle session %s: %w", id, err)
	case settled:
		h.syncSettledTitle(ctx, id)
	}
	return true, nil
}

// syncSettledTitle persists a title the Agent reported in a crashed Run that
// Runner.Settle just ended, unless the person already named the Session.
// It checks the exact Record snapshot inside store.OpenWriter so a concurrent
// local or remote human rename can never be overwritten.
func (h *Harness) syncSettledTitle(ctx context.Context, id string) {
	// [DATA-LOSS] the title the Agent reported in the Run left running was kept in the stopped Daemon's memory alone, so it is stored from the Record's Messages.
	defer h.storing.Lock(id)()
	if f, ok := h.sessions.factsOf(id); ok && f.byPerson {
		return
	}
	var reported string
	check := func(rec *record.Record) error {
		title, behind := titleBehind(rec.Snapshot())
		if !behind {
			return errSuperseded
		}
		reported = title
		return nil
	}
	report := func(rec *record.Record) { rec.Set(contract.SessionTitle, reported) }
	if err := h.takeOver(context.WithoutCancel(ctx), id, check, report); err != nil {
		return
	}
	h.sessions.store(id, map[string]string{contract.SessionTitle: reported})
	h.hub.send(contract.NoticeSessions)
}
