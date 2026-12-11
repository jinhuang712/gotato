package host

import (
	"context"
	"maps"
	"slices"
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
// refuses it with ErrDraining. A Session that does not exist returns a
// not-found error.
func (r *Runner) SetMetadata(ctx context.Context, sessionID string, metadata map[string]string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	// [CONTRACT] a key under the Runner's prefix is refused before anything is written, as in a Run's Update.
	if err := refuseReserved(metadata); err != nil {
		return err
	}
	if len(metadata) == 0 {
		return nil
	}
	if r.Draining() {
		return ErrDraining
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
	return r.sessionLock(ctx, sessionID, QueuePolicyWait, func() error {
		return r.setMetadataLocked(ctx, sessionID, metadata)
	})
}

// setMetadataLocked is SetMetadata under the Session lock: it claims the
// Session, sets the keys in sorted order, releases it, and keeps it warm when
// its Agent is known.
func (r *Runner) setMetadataLocked(ctx context.Context, sessionID string, metadata map[string]string) error {
	writer, early, _, err := r.acquire(ctx, sessionID)
	if err != nil {
		return err
	}
	s := writer.Record()
	agentName, _ := s.Get(metaAgent)
	r.publishOpened(writer, early, agentName)
	for _, key := range slices.Sorted(maps.Keys(metadata)) {
		s.Set(key, metadata[key])
	}
	if err := r.releaseWriter(ctx, writer); err != nil {
		return err
	}
	// The write needs no Agent; only a Session whose Agent is known stays warm.
	if spec, err := r.agentOf(ctx, s); err == nil {
		r.keepWarm(writer, spec)
	}
	return nil
}
