package host

import (
	"context"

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
	return func(ctx context.Context) error { return r.sameEpoch(ctx, sessionID, epoch) }
}

// sameEpoch asks the store whether the Record still has epoch, and returns
// ErrCannotResume, which names the Record there is now, when it has not.
func (r *Runner) sameEpoch(ctx context.Context, sessionID, epoch string) error {
	same, err := sameRecord(ctx, r.store.Records, sessionID, epoch)
	if err != nil || same {
		return storeFailureOf(ctx, err)
	}
	now, err := r.store.Records.Load(ctx, sessionID)
	if err != nil {
		return storeFailureOf(ctx, err)
	}
	return recordReplaced(now)
}

// recordReplaced ends a stream whose Record was created again as now.
func recordReplaced(now record.Loaded) error {
	return cannotResume("the Record was created again", now.Header.Epoch, now.Seq)
}
