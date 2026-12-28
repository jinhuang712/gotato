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
// to the next one, or to the end of this Harness. It goes on until nothing is
// left that came up meanwhile.
func (h *Harness) keep(id string, update map[string]string) {
	h.sessions.note(id, update)
	_ = h.flushPending(id, update)
}

// flushPending persists the latest pending values, or says why the store did not
// take them. The supplied update is the fallback for a Session whose facts have
// not been loaded.
func (h *Harness) flushPending(id string, update map[string]string) error {
	defer h.storing.Lock(id)()
	for update = h.sessions.startWrite(id, update); len(update) > 0; update = h.sessions.startWrite(id, nil) {
		err := h.writeMetadata(id, update)
		h.sessions.endWrite(id, update, err)
		if err != nil {
			return err
		}
	}
	return nil
}

// storeAllLeft tries once more to write what the store did not take of every
// Session, once the Runner is closed and holds none.
func (h *Harness) storeAllLeft(ctx context.Context) error {
	var errs []error
	for id, f := range h.sessions.unstored() {
		errs = append(errs, h.storeLeft(ctx, id, f))
	}
	return errors.Join(errs...)
}

func (h *Harness) storeLeft(ctx context.Context, id string, f facts) error {
	defer h.storing.Lock(id)()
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
