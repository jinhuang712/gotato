package harness

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
)

// recoverRetry is how often the Harness looks again at a Session whose
// last holder still counts as alive.
const recoverRetry = time.Second

// sessionsPrefix starts the runtime's routes of one Session.
const sessionsPrefix = "/v1/sessions/"

// recovering serves next after settling the Session the path names, so a
// Client that reads or runs it sees it settled.
func (h *Harness) recovering(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rest, ok := strings.CutPrefix(r.URL.Path, sessionsPrefix); ok {
			if id, _, _ := strings.Cut(rest, "/"); id != "" {
				h.settle(r.Context(), id)
			}
		}
		next.ServeHTTP(w, r)
	})
}

// settle settles the Session once in the life of this Harness, and again after
// another Daemon ran it: a Run that a stopped Daemon left running is ended as
// interrupted. A tool call it left without a result gets none: the runtime
// answers it at each load, and the model decides what to do. A Session whose
// last holder still counts as alive is settled once that holder lapses.
func (h *Harness) settle(ctx context.Context, id string) {
	if h.isSettled(id) || h.isRunning(id) {
		return
	}
	unlock := h.settleLocks.lock(id)
	defer unlock()
	if h.isSettled(id) || h.isRunning(id) {
		return
	}
	done, err := h.settleNow(ctx, id)
	switch {
	case err != nil:
		// [FAILURE-CLASS] a Session that cannot be read now is settled on a later read.
		return
	case done:
		h.markSettled(id)
	default:
		h.startSettleWait(id)
	}
}

func (h *Harness) isSettled(id string) bool {
	if h.multiInstance() {
		return false
	}
	h.settleMu.Lock()
	defer h.settleMu.Unlock()
	return h.settled[id]
}

func (h *Harness) markSettled(id string) {
	if h.multiInstance() {
		return
	}
	h.settleMu.Lock()
	h.settled[id] = true
	h.settleMu.Unlock()
}

func (h *Harness) startSettleWait(id string) {
	h.settleMu.Lock()
	defer h.settleMu.Unlock()
	if !h.waiting[id] {
		h.waiting[id] = true
		h.settles.Go(func() { h.settleLater(id) })
	}
}

// unsettle has the Session settled again: another Daemon ran it since, and may
// have left a Run running.
func (h *Harness) unsettle(id string) {
	h.settleMu.Lock()
	defer h.settleMu.Unlock()
	delete(h.settled, id)
}

// settleLater settles the Session once its last holder lapses, or stops
// with the Harness. Transient read or write errors retry on subsequent ticks
// rather than abandoning settlement.
func (h *Harness) settleLater(id string) {
	ticker := time.NewTicker(recoverRetry)
	defer ticker.Stop()
	for {
		select {
		case <-h.ctx.Done():
			h.stopWaiting(id)
			return
		case <-ticker.C:
			if h.settleStep(id) {
				return
			}
		}
	}
}

func (h *Harness) stopWaiting(id string) {
	h.settleMu.Lock()
	delete(h.waiting, id)
	h.settleMu.Unlock()
}

func (h *Harness) settleStep(id string) bool {
	unlock := h.settleLocks.lock(id)
	defer unlock()
	done, err := h.settleNow(h.ctx, id)
	if !done && !errors.Is(err, record.ErrNotFound) {
		return false
	}
	h.settleMu.Lock()
	if done && !h.multiInstance() {
		h.settled[id] = true
	}
	delete(h.waiting, id)
	h.settleMu.Unlock()
	return true
}

// settleNow settles the Session if it needs it. It reports false, with no
// error, when the holder of a Session in use still counts as alive.
func (h *Harness) settleNow(ctx context.Context, id string) (bool, error) {
	settled, err := h.runner.Settle(ctx, id)
	switch {
	case models.IsCode(err, host.CodeNotWriter):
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
	persistCtx, cancel := detachedPersistContext(ctx)
	defer cancel()
	unlock := h.titleLocks.lock(id)
	defer unlock()
	if f, ok := h.cached(id); ok && f.byPerson {
		return
	}
	var reported string
	check := func(rec *record.Record) error {
		title, behind := titleBehind(rec.Snapshot())
		if !behind {
			return errPendingSuperseded
		}
		reported = title
		return nil
	}
	if err := h.takeOverDirect(persistCtx, id, check, func(rec *record.Record) {
		rec.Set(contract.SessionTitle, reported)
	}); err != nil {
		return
	}
	h.retitled(id, reported)
}
