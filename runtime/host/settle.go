package host

import (
	"context"
	"errors"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// settleMaxAttempts bounds how many times Settle retries after a conditional
// Append conflict caused by another Instance writing the Record concurrently.
const settleMaxAttempts = 5

// Settle ends what a stopped or crashed Instance left on the Session it held: a
// Run is ended as interrupted, a message that waited for one is dropped, and
// the Session's Claim is released. It starts no Run and loads no AgentProfile,
// and reports whether there was anything to settle.
//
// When nobody holds the Session, Settle writes nothing (neither to the Record
// nor to Liveness) and returns (false, nil). When this Instance is at work on
// it, it returns (false, nil) too. When another live Instance holds the
// Session, it returns (false, not_writer) with that Instance's advertised
// address. A draining Runner refuses with ErrDraining, and a missing Session
// returns a not-found error.
func (r *Runner) Settle(ctx context.Context, sessionID string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if r.Draining() {
		return false, ErrDraining
	}
	if len(r.runs.Of(sessionID)) > 0 {
		// [SECURITY] ask the store first so a caller it refuses cannot probe active Sessions.
		return false, r.reachStore(ctx, sessionID)
	}
	needs, err := r.needsSettle(ctx, sessionID)
	if err != nil || !needs {
		return false, err
	}
	if err := r.live(ctx); err != nil {
		return false, err
	}
	var settled bool
	err = r.sessionLock(ctx, sessionID, QueuePolicyWait, func() error {
		var settleErr error
		settled, settleErr = r.settleLocked(ctx, sessionID)
		return settleErr
	})
	return settled, err
}

// needsSettle checks read-only whether sessionID was left for this Instance to
// settle, without writing to Records or Liveness. It reads the store directly
// rather than trusting warm Writer.Stale, because Stale ignores Record epochs
// and could miss a deleted-and-recreated crashed Session with a shorter log.
func (r *Runner) needsSettle(ctx context.Context, sessionID string) (bool, error) {
	rec, err := store.Open(ctx, r.store.Records, sessionID)
	if err != nil {
		return false, storeFailureOf(ctx, err)
	}
	if holder, _ := rec.Holder(); holder.Instance == r.id() && r.locks.isHeld(sessionID) {
		// [LIVENESS] this Instance is at work on it, as in a compaction, which a caller that only looks does not wait for.
		return false, nil
	}
	return r.settleable(ctx, rec)
}

// settleable reports whether the holder of rec is gone, with a Run open or not:
// another Instance that is alive is answered not_writer, and this one is gone
// when nothing here is at work on the Session, as after a release that failed.
func (r *Runner) settleable(ctx context.Context, rec *record.Record) (bool, error) {
	if _, busy := rec.Holder(); !busy {
		return false, nil
	}
	writer, err := r.userToYieldTo(ctx, rec)
	if err != nil {
		return false, storeFailureOf(ctx, err)
	}
	if writer != nil {
		return false, notWriter(*writer)
	}
	return true, nil
}

// settleLocked claims, settles, and releases sessionID atomically under the
// Session lock. Another Instance settling or claiming concurrently causes a
// conflict; the loop reloads the new snapshot and stops once settled or held.
func (r *Runner) settleLocked(ctx context.Context, sessionID string) (bool, error) {
	if len(r.runs.Of(sessionID)) > 0 {
		return false, nil
	}
	var lastErr error
	for range settleMaxAttempts {
		settled, retry, err := r.trySettleOnce(ctx, sessionID)
		if !retry {
			return settled, err
		}
		lastErr = err
	}
	return false, storeFailureOf(ctx, lastErr)
}

// trySettleOnce runs one atomic settle attempt and reports whether a store
// conflict warrants reloading the Record and retrying.
func (r *Runner) trySettleOnce(ctx context.Context, sessionID string) (settled, retry bool, err error) {
	if err := ctx.Err(); err != nil {
		return false, false, err
	}
	if r.Draining() {
		return false, false, ErrDraining
	}
	if err := r.live(ctx); err != nil {
		return false, false, err
	}
	writer, err := r.loadToClaim(ctx, sessionID)
	if err != nil {
		return false, false, storeFailureOf(ctx, err)
	}
	left, err := r.settleable(ctx, writer.Record())
	if err != nil {
		return false, false, err
	}
	if left {
		err = r.settleRecord(ctx, writer)
	}
	switch {
	case err == nil:
		r.dropOutdatedCopy(sessionID)
		return left, false, nil
	case errors.Is(err, store.ErrConflict) && !lapsed(err):
		return false, true, err
	}
	return false, false, storeFailureOf(ctx, err)
}

// dropOutdatedCopy drops the warm copy of a Session, under its lock, because
// Settle saw or wrote newer Entries in the store.
func (r *Runner) dropOutdatedCopy(sessionID string) {
	if entry := r.warm.Get(sessionID); entry != nil {
		r.recaps.drop(sessionID)
		r.dropCopy(entry, core.UnloadWhyTakenOver)
	}
}
