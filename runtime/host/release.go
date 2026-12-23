package host

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"

	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/runtime/store"
)

// releaseSet holds the Sessions whose release write failed. The Claim still
// names this Instance, so the Session is marked busy under a live holder until
// the heartbeat writes the release again (repairReleases).
type releaseSet struct {
	mu  sync.Mutex
	ids map[string]struct{}
}

// mark remembers a Session whose release write failed.
func (s *releaseSet) mark(sessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ids == nil {
		s.ids = map[string]struct{}{}
	}
	s.ids[sessionID] = struct{}{}
}

// take returns the marked Sessions and clears their marks, so a mark set from
// now on is a new failure.
func (s *releaseSet) take() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := slices.Collect(maps.Keys(s.ids))
	clear(s.ids)
	return ids
}

// repairReleases writes again the release of each Session that this Instance
// failed to release. It runs on every heartbeat tick, whose time bounds ctx, so a
// Session is busy under an idle holder for a third of the Liveness TTL after the
// store returns, not for good. A Session that is no longer this Instance's, or
// no longer busy, or gone, is forgotten.
func (r *Runner) repairReleases(ctx context.Context) {
	for _, id := range r.releases.take() {
		if !r.repairRelease(ctx, id) {
			r.releases.mark(id)
		}
	}
}

// repairRelease releases one Session, under the Session's lock when it is free.
// It reports whether the Session needs no more attempts.
func (r *Runner) repairRelease(ctx context.Context, sessionID string) bool {
	// [OWNERSHIP] a Run holding the Session lock owns its release, and may have made the mark; it stays for the next tick.
	if r.locks.tryAcquire(sessionID) != nil {
		return false
	}
	defer r.locks.release(sessionID)
	writer, err := r.loadToClaim(ctx, sessionID)
	if err != nil {
		// A Session that is gone has nothing to release.
		return errors.Is(err, record.ErrNotFound)
	}
	// [OWNERSHIP] only a Claim held by this Instance is released here.
	if claim, busy := writer.Record().Holder(); !busy || claim.Instance != r.id() {
		return true
	}
	err = r.settleRecord(ctx, writer)
	return err == nil || errors.Is(err, record.ErrNotFound)
}

// settleRecord claims a loaded Session and releases it in one write, which
// settles what its last writer left: its Run is ended as interrupted.
func (r *Runner) settleRecord(ctx context.Context, writer *store.Writer) error {
	rec := writer.Record()
	feed := r.feeds.use(keyOf(rec), agentName(rec))
	defer feed.done()
	if err := claimIdleWriter(writer, ctx, claimWhyOf(rec), feed.publish); err != nil {
		return err
	}
	r.endOutdated(ctx, rec.ID(), rec.RecordEpoch())
	return nil
}
