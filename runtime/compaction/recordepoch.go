package compaction

import (
	"context"
	"errors"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// sameRecord reports whether the Record stored under id is the one with this
// epoch (Record.RecordEpoch). A reference from one Record to another's log
// (SpilledResult, SegmentSource) keeps the epoch, so that a Record deleted and
// created again under the same ID is not read as the one the reference meant.
// It is false when there is no Record under id. An empty epoch is a reference
// that has none, and any Record under id is then the same. A log that is not
// Records is asked for the Record's first Entry, and when that was removed, or
// holds no epoch, the answer is false.
func sameRecord(ctx context.Context, log EntryLog, id, epoch string) (bool, error) {
	if epoch == "" {
		return true, nil
	}
	if store, ok := log.(interface {
		Load(ctx context.Context, id string) (record.Loaded, error)
	}); ok {
		loaded, err := store.Load(ctx, id)
		if errors.Is(err, record.ErrNotFound) {
			return false, nil
		}
		return err == nil && loaded.Header.Epoch == epoch, err
	}
	// [CONTRACT] an EntryLog that is not Records has no Load; the exported Extension is asked for the first Entry.
	created, err := firstEpoch(ctx, log, id)
	if errors.Is(err, record.ErrNotFound) {
		return false, nil
	}
	return created == epoch, err
}

// firstEpoch is the epoch that the first Entry of the Record under id holds,
// or "" when that Entry is not there.
func firstEpoch(ctx context.Context, log EntryLog, id string) (string, error) {
	entries, err := log.Log(ctx, id, 0, 1)
	if err != nil || len(entries) == 0 || entries[0].Seq != 1 || entries[0].Kind != core.EventKindSessionCreated {
		return "", err
	}
	event, err := entries[0].Event(models.SessionID(id))
	created, _ := event.(core.SessionCreated)
	return created.RecordEpoch, err
}
