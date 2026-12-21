package harness

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

var (
	// errHolderAlive signals that a live Instance still holds the Record when
	// takeOver inspected the exact snapshot it was about to claim.
	errHolderAlive = models.ErrorOf(host.CodeNotWriter, "harness: another live instance holds the session")
	// errNotLeftRunning signals that another Instance already settled the Run
	// before settleLeft claimed the Record.
	errNotLeftRunning = models.ErrorOf(models.CodeInvalidState, "harness: session is no longer left running")
)

// recoverSuffix marks the Instance name the Harness settles a stopped
// Daemon's Session under, apart from the Runner's own.
const recoverSuffix = "-recover"

// recoverRetry is how often the Harness looks again at a Session whose
// last holder still counts as alive.
const recoverRetry = time.Second

// persistTimeout bounds detached metadata and settlement store writes so a
// stalled database or liveness backend cannot leak goroutines indefinitely.
const persistTimeout = 15 * time.Second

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
	// [WORKAROUND] the runtime ends a Run its writer left running only when another writer takes the Session over, and a Client shows what is stored; the detour goes when the Runner has a call that does it.
	rec, err := store.Open(ctx, h.store.Records, id)
	if err != nil {
		return false, fmt.Errorf("harness: read session %s to settle it: %w", id, err)
	}
	if !leftRunning(rec) {
		return true, nil
	}
	holder, busy := rec.Holder()
	if busy && holder.Instance == h.runner.Instance() {
		return true, nil
	}
	if busy {
		if alive, err := h.holderAlive(ctx, holder); alive || err != nil {
			return false, err
		}
	}
	err = h.settleLeft(ctx, id)
	if errors.Is(err, errHolderAlive) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// settleLeft ends the Run a stopped Daemon left running, and stores the title
// the Agent reported in it.
func (h *Harness) settleLeft(ctx context.Context, id string) error {
	// [DATA-LOSS] the title the Agent reported in the Run left running was kept in the stopped Daemon's memory alone, so it is stored from the Record's Messages.
	title := ""
	err := h.takeOver(ctx, id, requireLeftRunning, func(rec *record.Record) {
		if reported, behind := titleBehind(rec); behind {
			rec.Set(contract.SessionTitle, reported)
			title = reported
		}
	})
	if errors.Is(err, errNotLeftRunning) {
		return nil
	}
	if err == nil && title != "" {
		h.retitled(id, title)
	}
	return err
}

func requireLeftRunning(rec *record.Record) error {
	if !leftRunning(rec) {
		return errNotLeftRunning
	}
	return nil
}

// reread reads the facts of a Session from the store again before a Run:
// another Daemon may have run it since, on another model or under other rules.
func (h *Harness) reread(ctx context.Context, id string) (facts, error) {
	rec, err := store.Open(ctx, h.store.Records, id)
	if err != nil {
		return facts{}, fmt.Errorf("harness: read session %s: %w", id, err)
	}
	info := rec.Info()
	f := factsOf(info.Metadata, info.Runs, info.CreatedAt)
	f.stopped = lostStop(rec)
	return h.remember(id, f), nil
}

// lostStop returns the Session's last Run when that Run was stopped and its
// notice is not in the Record. The notice waits there until the next Run, so
// one that does not wait was never written.
// [LIMITATION] the Record is read from its last Checkpoint, so a Run that a compaction followed before its Daemon stopped is not seen.
func lostStop(rec *record.Record) models.RunID {
	runs := rec.Runs()
	if len(runs) == 0 || runs[len(runs)-1].Status != core.RunStatusCanceled {
		return ""
	}
	for _, waiting := range rec.PendingNotices() {
		if waiting.Kind == postoffice.NoticeRunStopped {
			return ""
		}
	}
	return runs[len(runs)-1].RunID
}

// leftRunning reports whether the Session's last Run never ended.
func leftRunning(rec *record.Record) bool {
	runs := rec.Runs()
	return len(runs) > 0 && runs[len(runs)-1].EndedAt.IsZero()
}

// writerInfo identifies another live Instance currently holding a Session.
type writerInfo struct {
	instance string
	address  string
}

// activeWriter returns the live Instance that currently holds a Claim on id
// elsewhere, or false when no other live Instance holds id.
func (h *Harness) activeWriter(ctx context.Context, id string) (writerInfo, bool) {
	return h.activeWriterCached(ctx, id, nil)
}

func (h *Harness) activeWriterCached(ctx context.Context, id string, cache map[string]store.InstanceState) (writerInfo, bool) {
	writer, ok, _ := h.activeWriterStatus(ctx, id, cache)
	return writer, ok
}

func (h *Harness) activeWriterStatus(ctx context.Context, id string, cache map[string]store.InstanceState) (writerInfo, bool, error) {
	rec, err := store.Open(ctx, h.store.Records, id)
	if err != nil {
		return writerInfo{}, false, err
	}
	holder, busy := rec.Holder()
	if !busy || holder.Instance == "" || holder.Instance == h.runner.Instance() {
		return writerInfo{}, false, nil
	}
	state, err := h.lookupInstanceState(ctx, holder.Instance, cache)
	if err != nil || !state.Alive {
		return writerInfo{}, false, err
	}
	return writerInfo{instance: holder.Instance, address: state.Address}, true, nil
}

func (h *Harness) lookupInstanceState(ctx context.Context, instance string, cache map[string]store.InstanceState) (store.InstanceState, error) {
	if cache != nil {
		if state, ok := cache[instance]; ok {
			return state, nil
		}
	}
	state, err := h.store.Liveness.Instance(ctx, instance)
	if err != nil {
		return store.InstanceState{}, err
	}
	if cache != nil {
		cache[instance] = state
	}
	return state, nil
}

// holderAlive reports whether the holder of a Session in use counts as
// alive, so that the Session is still its.
func (h *Harness) holderAlive(ctx context.Context, holder record.Claim) (bool, error) {
	if holder.Instance == "" {
		return false, nil
	}
	state, err := h.store.Liveness.Instance(ctx, holder.Instance)
	if err != nil {
		return false, fmt.Errorf("harness: ask whether %s is alive: %w", holder.Instance, err)
	}
	return state.Alive, nil
}

// takeOver takes the Session over and lets it go, which ends a Run left
// running as interrupted. It checks holder liveness (and extraCheck, if any)
// on the exact Record loaded by store.OpenWriter so its conditional Append can
// never claim or interrupt a live Run. change, when given, writes into the
// Record in between.
func (h *Harness) takeOver(ctx context.Context, id string, extraCheck func(*record.Record) error, change func(*record.Record)) error {
	// [DATA-LOSS] a Client that goes away does not cut the settling write short, while still bounding store I/O.
	persistCtx, cancel := detachedPersistContext(ctx)
	defer cancel()
	return h.takeOverDirect(persistCtx, id, extraCheck, change)
}

func (h *Harness) takeOverBounded(ctx context.Context, id string, extraCheck func(*record.Record) error, change func(*record.Record)) error {
	persistCtx, cancel := boundedPersistContext(ctx)
	defer cancel()
	return h.takeOverDirect(persistCtx, id, extraCheck, change)
}

func detachedPersistContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), persistTimeout)
}

func boundedPersistContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		return context.WithTimeout(context.Background(), persistTimeout)
	}
	return context.WithTimeout(ctx, persistTimeout)
}

func (h *Harness) takeOverDirect(ctx context.Context, id string, extraCheck func(*record.Record) error, change func(*record.Record)) error {
	guarded := checkedRecords{
		Records: h.store.Records,
		check: func(ctx context.Context, rec *record.Record) error {
			if err := h.checkTakeOverHolder(ctx, rec); err != nil {
				return err
			}
			if extraCheck != nil {
				return extraCheck(rec)
			}
			return nil
		},
	}
	writer, err := store.OpenWriter(ctx, guarded, id, h.instanceName()+recoverSuffix)
	if err != nil {
		return fmt.Errorf("harness: open session %s to settle it: %w", id, err)
	}
	if change != nil {
		change(writer.Record())
	}
	if err := writer.Release(ctx); err != nil {
		return fmt.Errorf("harness: settle session %s: %w", id, err)
	}
	return nil
}

func (h *Harness) checkTakeOverHolder(ctx context.Context, rec *record.Record) error {
	holder, busy := rec.Holder()
	if !busy || holder.Instance == "" {
		return nil
	}
	if holder.Instance == h.runner.Instance() {
		return errHolderAlive
	}
	alive, err := h.holderAlive(ctx, holder)
	if err != nil {
		return err
	}
	if alive {
		return errHolderAlive
	}
	return nil
}

// checkedRecords wraps store.Records to inspect the exact Loaded snapshot
// inside store.OpenWriter before OpenWriter appends its Claim.
type checkedRecords struct {
	store.Records
	check func(ctx context.Context, rec *record.Record) error
}

func (c checkedRecords) Load(ctx context.Context, id string) (record.Loaded, error) {
	loaded, err := c.Records.Load(ctx, id)
	if err != nil {
		return record.Loaded{}, err
	}
	rec, err := store.Open(ctx, loadedRecords{loaded: loaded}, id)
	if err != nil {
		return record.Loaded{}, err
	}
	if err := c.check(ctx, rec); err != nil {
		return record.Loaded{}, err
	}
	return loaded, nil
}

type loadedRecords struct {
	store.Records
	loaded record.Loaded
}

func (l loadedRecords) Load(context.Context, string) (record.Loaded, error) {
	return l.loaded, nil
}
