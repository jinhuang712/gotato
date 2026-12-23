package store

import (
	"context"
	"errors"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// loadedRecord is a Record as it was loaded, which nobody has claimed yet.
type loadedRecord struct {
	rec *record.Record
	// took is how long the store took.
	took time.Duration
}

// load loads a Record from its facts, for a Writer to claim it. Loading changes
// nothing, so a store that failed did not run anything.
func load(ctx context.Context, store Records, id string) (loadedRecord, error) {
	began := time.Now()
	loaded, err := store.Load(ctx, id)
	took := time.Since(began)
	if err != nil {
		if ctx.Err() != nil {
			// The caller left, which is no failure of the store.
			return loadedRecord{}, err
		}
		failure := storeFailure("the store could not read the Session's Record")
		failure.NotRun = true
		return loadedRecord{}, codedAs(failure, err)
	}
	rec, err := fromLoaded(loaded)
	return loadedRecord{rec: rec, took: took}, err
}

// Open loads a Record from its facts since the last Checkpoint, for reading
// only: everything a Run needs, with the Run records since that Checkpoint and
// none of its log Entries.
func Open(ctx context.Context, store Records, id string) (*record.Record, error) {
	loaded, err := store.Load(ctx, id)
	if err != nil {
		return nil, err
	}
	return fromLoaded(loaded)
}

// View loads a Record from its whole log, for reading only: its facts, every
// Run record, and its Events.
func View(ctx context.Context, store Records, id string) (*record.Record, error) {
	entries, err := store.Log(ctx, id, 0, 0)
	if err != nil {
		return nil, err
	}
	return viewRecord(entries)
}

// StoredEvents reads a Record's stored Events after number after from store,
// in order, as typed Events: at most limit of them, or all when limit is 0 or
// less. A tool_result_spilled Event comes without its body, as a subscriber
// sees it: read_result reads the body.
func StoredEvents(ctx context.Context, store Records, id string, after uint64, limit int) ([]core.Event, error) {
	entries, err := store.Log(ctx, id, after, limit)
	if err != nil {
		return nil, err
	}
	events := make([]core.Event, 0, len(entries))
	for _, entry := range entries {
		event, err := entry.Event(models.SessionID(id))
		if err != nil {
			return nil, err
		}
		events = append(events, withoutBody(event))
	}
	return events, nil
}

// storeFailure is a store_failure of a Writer's work with its store.
func storeFailure(message string) *models.RuntimeError {
	failure := models.ErrorOf(models.CodeStoreFailure, message)
	failure.Operation = "store.Writer"
	return failure
}

// codedAs gives the error of a store the code a caller can act on. An error to
// which the store gave a code (ErrExists, ErrConflict, record.ErrNotFound,
// ErrInvalidID) passes as it is; any other becomes failure, with err as its
// cause.
func codedAs(failure *models.RuntimeError, err error) error {
	if _, coded := errors.AsType[*models.RuntimeError](err); coded {
		return err
	}
	failure.Cause = err
	return failure
}
