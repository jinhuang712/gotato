package harness

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/runtime/record"
)

// change writes update into the metadata of the Session, and into its facts once
// it is stored.
func (h *Harness) change(id string, update map[string]string) error {
	if err := h.writeMetadata(id, update); err != nil {
		return err
	}
	h.sessions.store(id, h.withNamedWorkspace(update))
	return nil
}

// keep takes update for so at once, and stores it. A write that fails leaves it
// to the next one, or to the end of this Harness.
func (h *Harness) keep(id string, update map[string]string) {
	h.sessions.note(id, update)
	defer h.storing.Lock(id)()
	if f, held := h.sessions.factsOf(id); held {
		update = f.unstored
	}
	if len(update) > 0 {
		_ = h.change(id, update)
	}
}

// keepEach stores value under key by itself, for a key of which a reader needs
// every value it ever had: of what waits for keep, only the last is written. A
// value that cannot be stored now is left to keep.
//
// [LIMITATION] of several values that could not be stored, only the last is kept, since the facts hold one for each key.
func (h *Harness) keepEach(id, key, value string) {
	defer h.storing.Lock(id)()
	update := map[string]string{key: value}
	if h.change(id, update) != nil {
		h.sessions.note(id, update)
	}
}

// storeAllLeft writes what waits to be stored of every Session, once the Runner
// is closed and holds none.
func (h *Harness) storeAllLeft(ctx context.Context) error {
	var errs []error
	for id, f := range h.sessions.unstored() {
		errs = append(errs, h.storeLeft(ctx, id, f))
	}
	return errors.Join(errs...)
}

func (h *Harness) storeLeft(ctx context.Context, id string, f facts) error {
	defer h.storing.Lock(id)()
	// [WORKAROUND] a draining Runner refuses metadata writes; remove this once it can save pending titles during shutdown.
	var left map[string]string
	check := func(rec *record.Record) error {
		if left = f.leftFor(h.factsOfInfo(rec.Info())); len(left) == 0 {
			return errSuperseded
		}
		return nil
	}
	err := h.takeOver(ctx, id, check, func(rec *record.Record) {
		for _, key := range slices.Sorted(maps.Keys(left)) {
			rec.Set(key, left[key])
		}
	})
	if err == nil {
		h.sessions.store(id, left)
		return nil
	}
	if errors.Is(err, errHolderAlive) || errors.Is(err, errSuperseded) || isNotFound(err) {
		return nil
	}
	return err
}

// writeMetadata writes metadata through the Runner, even if the watch was
// canceled, while bounding the store write by persistTimeout.
func (h *Harness) writeMetadata(id string, update map[string]string) error {
	ctx, cancel := detached(h.ctx)
	defer cancel()
	if err := h.runner.SetMetadata(ctx, id, update); err != nil {
		return fmt.Errorf("harness: write the metadata of session %s: %w", id, err)
	}
	return nil
}
