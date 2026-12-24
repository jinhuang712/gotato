package host

import (
	"context"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// loadForStream loads the Record a client's stream opens on and checks that the
// client's position still means what it thinks: its epoch and number must be the
// Record's (ErrCannotResume).
func (r *Runner) loadForStream(ctx context.Context, sessionID string, from StreamFrom) (record.Loaded, error) {
	loaded, err := r.store.Records.Load(ctx, sessionID)
	if err != nil {
		return loaded, storeFailureOf(ctx, err)
	}
	epoch := loaded.Header.Epoch
	if from.RecordEpoch != "" && from.RecordEpoch != epoch {
		return loaded, cannotResume("the Record is not the one the client saw", epoch, loaded.Seq)
	}
	if from.After > loaded.Seq {
		return loaded, cannotResume("the position is past the Record's last Event", epoch, loaded.Seq)
	}
	return loaded, nil
}

// epochVerifier returns the check of a stream bound to a Record's epoch.
// The epoch is checked after every read of the Record that returned Events,
// and before they are delivered: an epoch never comes back, so if the Record
// still has the stream's epoch after the read, the Events came from it.
func (r *Runner) epochVerifier(sessionID, epoch string) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		// The first Entry names the epoch, and one Entry is read at the same
		// cost however long the Record is. Only where it does not show this
		// epoch is the whole Record loaded.
		first, err := r.firstEpoch(ctx, sessionID)
		if err != nil || first == epoch {
			return err
		}
		return r.sameEpoch(ctx, sessionID, epoch)
	}
}

// firstEpoch is the epoch the first Entry of a Record names, and "" for a
// Record whose first Entry names none.
func (r *Runner) firstEpoch(ctx context.Context, sessionID string) (string, error) {
	entries, err := r.store.Records.Log(ctx, sessionID, 0, 1)
	if err != nil || len(entries) == 0 || entries[0].Kind != core.EventKindSessionCreated {
		return "", storeFailureOf(ctx, err)
	}
	event, err := entries[0].Event(models.SessionID(sessionID))
	if created, ok := event.(core.SessionCreated); ok {
		return created.RecordEpoch, err
	}
	return "", err
}

// sameEpoch reads the Record again, and returns ErrCannotResume when its epoch
// is not epoch.
func (r *Runner) sameEpoch(ctx context.Context, sessionID, epoch string) error {
	now, err := r.store.Records.Load(ctx, sessionID)
	if err == nil && now.Header.Epoch != epoch {
		return recordReplaced(now)
	}
	return storeFailureOf(ctx, err)
}

// recordReplaced ends a stream whose Record was created again as now.
func recordReplaced(now record.Loaded) error {
	return cannotResume("the Record was created again", now.Header.Epoch, now.Seq)
}
