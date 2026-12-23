package harness

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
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

// settler remembers which Sessions were settled and which wait for their last
// holder to lapse, and runs the background work that Close waits for.
// [CONCURRENCY] mu is a leaf: no other lock is taken while it is held. The lock of one Session (lock) is not: Harness.settle holds it across the store I/O, and takes Harness.storing and then runLedger.mu under it. So the order is sessionLife, lock, storing, runLedger.mu, and nobody takes one with a later one held.
type settler struct {
	// sessions serializes the settling of each Session.
	sessions keyedLocker

	// mu guards the two sets.
	mu      sync.Mutex
	settled map[string]bool
	waiting map[string]bool

	// background counts the settle retries, the look at the other Daemons and
	// the first sweep of the Scratchpads.
	background sync.WaitGroup
}

func newSettler() settler {
	return settler{settled: map[string]bool{}, waiting: map[string]bool{}}
}

// lock lets one caller settle the Session at a time, and returns its unlock.
func (s *settler) lock(id string) func() { return s.sessions.lock(id) }

func (s *settler) isSettled(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settled[id]
}

func (s *settler) markSettled(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settled[id] = true
}

// unsettle has the Session settled again: another Daemon ran it since, and may
// have left a Run running.
func (s *settler) unsettle(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.settled, id)
}

// startWait runs retry in the background for a Session that waits for its last
// holder, unless one runs already. retry calls endWait when it is over.
func (s *settler) startWait(id string, retry func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.waiting[id] {
		s.waiting[id] = true
		s.background.Go(retry)
	}
}

// finishWait marks the Session settled and ends its wait in the same step.
func (s *settler) finishWait(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settled[id] = true
	delete(s.waiting, id)
}

// stopWait ends the wait of the Session without marking it settled.
func (s *settler) stopWait(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.waiting, id)
}

// runBackground runs work that waitBackground waits for.
func (s *settler) runBackground(work func()) { s.background.Go(work) }

// waitBackground returns once all background work is over.
func (s *settler) waitBackground() { s.background.Wait() }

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
	if h.isSettled(id) || h.isAdmitted(id) {
		return
	}
	defer h.settler.lock(id)()
	if h.isSettled(id) || h.isAdmitted(id) {
		return
	}
	done, err := h.settleNow(ctx, id)
	switch {
	case err != nil:
		// [FAILURE-CLASS] a Session that cannot be read now is settled on a later read.
		return
	case done:
		if !h.multiInstance() {
			h.settler.markSettled(id)
		}
	default:
		h.settler.startWait(id, func() { h.settleLater(id) })
	}
}

// isSettled reports whether the Session needs no settling. With other Instances
// on the Store none is ever remembered as settled: any may have run it since.
func (h *Harness) isSettled(id string) bool {
	return !h.multiInstance() && h.settler.isSettled(id)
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
			h.settler.stopWait(id)
			return
		case <-ticker.C:
			if h.settleStep(id) {
				return
			}
		}
	}
}

// settleStep tries once more to settle a waiting Session, and reports whether
// the wait is over.
func (h *Harness) settleStep(id string) bool {
	defer h.settler.lock(id)()
	done, err := h.settleNow(h.ctx, id)
	if !done && !errors.Is(err, record.ErrNotFound) {
		return false
	}
	if done && !h.multiInstance() {
		h.settler.finishWait(id)
	} else {
		h.settler.stopWait(id)
	}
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
	unlock := h.storing.lock(id)
	defer unlock()
	if f, ok := h.sessions.get(id); ok && f.byPerson {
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
	if err := h.takeOverDirect(persistCtx, id, check, func(rec *record.Record) {
		rec.Set(contract.SessionTitle, reported)
	}); err != nil {
		return
	}
	h.sessions.store(id, map[string]string{contract.SessionTitle: reported})
	h.hub.send(contract.NoticeSessions)
}
