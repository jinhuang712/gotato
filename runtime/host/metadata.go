package host

import (
	"context"
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/runtime/record"
)

// SetMetadata writes metadata into a Session. Each changed key is stored and
// published as a metadata_changed Event. An empty value deletes the key.
// A saved Run on this Instance writes through its Journal, with the open
// Run and Turn on each Event. A Run on another live Instance returns
// not_writer (NotRun, Retryable) with the Writer's advertised address.
// Between Runs the Runner claims, writes and releases the Session under its
// lock. If a local Run is releasing the Session or is unsaved, the write waits
// for that lock or for ctx to end.
//
// An empty map writes nothing and returns nil. A key under ReservedPrefix fails
// the call with ErrReservedKey before anything is written. A draining Runner
// writes what its Runs and the Sessions it held last still have to say until
// Close, and refuses a Session that another Instance held last with
// ErrDraining. A Session that does not exist returns a not-found error.
func (r *Runner) SetMetadata(ctx context.Context, sessionID string, metadata map[string]string) error {
	// [CONTRACT] a key under the Runner's prefix is refused before anything is written, as in a Run's Update.
	if err := refuseReserved(metadata); err != nil {
		return err
	}
	if len(metadata) == 0 {
		return nil
	}
	handle, err := r.liveRun(ctx, sessionID)
	if err != nil {
		return err
	}
	if handle != nil {
		err := handle.setMetadata(ctx, metadata)
		if err == nil || !gone(err) {
			return err
		}
	}
	if err := r.checkWriter(ctx, sessionID); err != nil {
		return err
	}
	return r.withClaim(ctx, sessionID, QueuePolicyWait, func(c *claimed) error {
		setAll(c.writer.Record(), metadata)
		return nil
	})
}

// setAll sets metadata on rec in the order of its keys, so the same change
// always writes the same Events.
func setAll(rec *record.Record, metadata map[string]string) {
	for _, key := range slices.Sorted(maps.Keys(metadata)) {
		rec.Set(key, metadata[key])
	}
}
