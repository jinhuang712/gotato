package host

import (
	"context"
	"maps"
	"slices"
)

// SetMetadata writes metadata into a Session outside a Run, as a Run with no
// prompt would: under the Session lock, claimed as this Runner's Instance,
// written and released before it returns. Each key is set as RunRequest.Update
// sets it, an empty value deleting the key, and each change is stored and
// published as a metadata_changed Event. A warm copy of the Session is the
// Writer it writes with, so the next Run sees the new values.
//
// An empty map writes nothing and returns nil. A key under ReservedPrefix fails
// the call with ErrReservedKey before anything is written. A draining Runner
// refuses it with ErrDraining. While a Run of this Runner holds the Session it
// is refused with ErrBusy whatever the queue policy: it does not wait for the
// Run. A Session running on another live Instance is waited for, up to
// Heartbeat.Wait, and then refused with busy, as for a Run; a Session that does
// not exist is record.ErrNotFound.
func (r *Runner) SetMetadata(ctx context.Context, sessionID string, metadata map[string]string) error {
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
	return r.sessionLock(ctx, sessionID, QueuePolicyReject, func() error {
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
