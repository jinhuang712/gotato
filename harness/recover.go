package harness

import (
	"context"
	"fmt"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

var (
	// errHolderAlive signals that a live Instance still holds the Record when
	// takeOver inspected the exact snapshot it was about to claim.
	errHolderAlive = models.ErrorOf(host.CodeNotWriter, "harness: another live instance holds the session")
)

// recoverSuffix marks the Instance name used by post-close metadata writes
// after the Runner has closed.
const recoverSuffix = "-recover"

// persistTimeout bounds detached metadata and settlement store writes so a
// stalled database or liveness backend cannot leak goroutines indefinitely.
const persistTimeout = 15 * time.Second

// openRecord opens a Session's authoritative Record from the Store.
func (h *Harness) openRecord(ctx context.Context, id string) (*record.Record, error) {
	return store.Open(ctx, h.store.Records, id)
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

// takeOverBounded claims the Session and lets it go for CAS-guarded metadata
// writes (post-close title flushes and settled title recovery) bounded by
// persistTimeout. It checks holder liveness (and extraCheck, if any) on the
// exact Record loaded by store.OpenWriter so its conditional Append can never
// claim or interrupt a live Run or overwrite a newer human rename.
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
