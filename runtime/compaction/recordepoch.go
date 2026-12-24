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
// that has none, and any Record under id is then the same.
//
// The first Entry names the epoch, and one Entry is read at the same cost
// however long the Record is. Only where it names none, because it was pruned,
// is the whole Record loaded for its Header. A log that is not Records has no
// Load, and the answer is then false.
func sameRecord(ctx context.Context, log EntryLog, id, epoch string) (bool, error) {
	if epoch == "" {
		return true, nil
	}
	named, err := firstEpoch(ctx, log, id)
	if store, ok := log.(recordLoader); ok && err == nil && named == "" {
		var loaded record.Loaded
		loaded, err = store.Load(ctx, id)
		named = loaded.Header.Epoch
	}
	if errors.Is(err, record.ErrNotFound) {
		return false, nil
	}
	return err == nil && named == epoch, err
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
