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

// errHolderAlive signals that a live Instance holds the Session that takeOver was
// to claim.
var errHolderAlive = models.ErrorOf(host.CodeNotWriter, "harness: another live instance holds the session")

// takeOverSuffix follows the name of this Instance in the Claim that takeOver
// holds, beside the Claims of the Runner.
const takeOverSuffix = "-recover"

// persistTimeout bounds a store write that goes on once its request is over.
// [LIVENESS] a stalled store does not keep such a write, or Close, for good.
const persistTimeout = 15 * time.Second

// detached is ctx without its end, and with persistTimeout in its place.
func detached(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), persistTimeout)
}

// openRecord opens a Session's authoritative Record from the Store.
func (h *Harness) openRecord(ctx context.Context, id string) (*record.Record, error) {
	return store.Open(ctx, h.store.Records, id)
}

// writerInfo identifies another live Instance currently holding a Session.
type writerInfo struct {
	instance string
	address  string
}

// writerElsewhere returns the live Instance other than this one that holds the
// Session id, and whether there is one: a Session that is gone has none. It
// fails when the store does not tell.
func (h *Harness) writerElsewhere(ctx context.Context, id string) (writer writerInfo, held bool, err error) {
	return h.writerIn(ctx, id, h.newInstanceLook())
}

// writerIn is writerElsewhere for a caller that asks it of many Sessions in one
// look.
func (h *Harness) writerIn(ctx context.Context, id string, look *instanceLook) (writer writerInfo, held bool, err error) {
	rec, err := h.openRecord(ctx, id)
	if isNotFound(err) {
		return writerInfo{}, false, nil
	}
	if err != nil {
		return writerInfo{}, false, err
	}
	holder, busy := rec.Holder()
	if !busy || holder.Instance == "" || holder.Instance == h.runner.Instance() {
		return writerInfo{}, false, nil
	}
	state, err := look.state(ctx, holder.Instance)
	if err != nil || !state.Alive {
		return writerInfo{}, false, err
	}
	return writerInfo{instance: holder.Instance, address: state.Address}, true, nil
}

// instanceLook asks the store of each Instance once.
type instanceLook struct {
	liveness store.Liveness
	seen     map[string]store.InstanceState
}

func (h *Harness) newInstanceLook() *instanceLook {
	return &instanceLook{liveness: h.store.Liveness, seen: map[string]store.InstanceState{}}
}

func (l *instanceLook) state(ctx context.Context, instance string) (store.InstanceState, error) {
	if state, ok := l.seen[instance]; ok {
		return state, nil
	}
	state, err := l.liveness.Instance(ctx, instance)
	if err != nil {
		return store.InstanceState{}, fmt.Errorf("harness: ask whether %s is alive: %w", instance, err)
	}
	l.seen[instance] = state
	return state, nil
}

// takeOver claims the Session for one write past the Runner, such as a title once
// the Runner is closed, and lets it go. It fails with errHolderAlive when a live
// Instance holds the Session, and with what check says of its Record.
// [OWNERSHIP] both look at the very Record that the Claim is appended to, so the write neither interrupts a Run nor passes over a newer title.
func (h *Harness) takeOver(ctx context.Context, id string, check func(*record.Record) error, change func(*record.Record)) error {
	ctx, cancel := context.WithTimeout(ctx, persistTimeout)
	defer cancel()
	records := checkedRecords{Records: h.store.Records, check: func(ctx context.Context, rec *record.Record) error {
		if err := h.checkHolder(ctx, rec); err != nil {
			return err
		}
		return check(rec)
	}}
	writer, err := store.OpenWriter(ctx, records, id, h.instanceName()+takeOverSuffix)
	if err != nil {
		return fmt.Errorf("harness: open session %s to settle it: %w", id, err)
	}
	change(writer.Record())
	if err := writer.Release(ctx); err != nil {
		return fmt.Errorf("harness: settle session %s: %w", id, err)
	}
	return nil
}

// checkHolder fails with errHolderAlive while a live Instance, this one among
// them, holds the Session of rec.
func (h *Harness) checkHolder(ctx context.Context, rec *record.Record) error {
	holder, busy := rec.Holder()
	if !busy || holder.Instance == "" {
		return nil
	}
	if holder.Instance == h.runner.Instance() {
		return errHolderAlive
	}
	state, err := h.newInstanceLook().state(ctx, holder.Instance)
	if err != nil {
		return err
	}
	if state.Alive {
		return errHolderAlive
	}
	return nil
}

// checkedRecords has check look at each Record that store.OpenWriter loads,
// before OpenWriter appends its Claim to it.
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

// loadedRecords gives store.Open what was loaded already.
type loadedRecords struct {
	store.Records

	loaded record.Loaded
}

func (l loadedRecords) Load(context.Context, string) (record.Loaded, error) {
	return l.loaded, nil
}
