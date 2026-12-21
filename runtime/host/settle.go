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

// Settle ends a Run that a stopped or crashed Instance left running on the
// Session, as interrupted, and releases the Session's Claim without starting a
// new Run or loading an AgentProfile. It reports whether it settled an open Run.
//
// When no Run is open on the Session, Settle writes nothing (neither to the
// Record nor to Liveness) and returns (false, nil). When a Run is open on this
// Instance, it returns (false, nil). When another live Instance holds the
// Session, it returns (false, not_writer) with that Instance's advertised
// address. A draining Runner refuses with ErrDraining, and a missing Session
// returns a not-found error.
func (r *Runner) Settle(ctx context.Context, sessionID string) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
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

// needsSettle checks read-only whether sessionID has an open Run that this
// Instance may settle, without writing to Records or Liveness.
func (r *Runner) needsSettle(ctx context.Context, sessionID string) (bool, error) {
	if r.warmCurrent(ctx, sessionID) {
		return false, nil
	}
	rec, err := store.Open(ctx, r.store.Records, sessionID)
	if err != nil {
		return false, storeFailureOf(ctx, err)
	}
	if openRun(rec) == "" {
		return false, nil
	}
	if err := r.checkLiveRemoteHolder(ctx, rec); err != nil {
		return false, err
	}
	return true, nil
}

// warmCurrent reports whether this Runner holds an up-to-date warm copy of
// sessionID, which guarantees no other Instance left an open Run since.
func (r *Runner) warmCurrent(ctx context.Context, sessionID string) bool {
	entry := r.warm.Get(sessionID)
	if entry == nil {
		return false
	}
	stale, err := entry.Value.writer.Stale(ctx)
	return err == nil && !stale
}

// checkLiveRemoteHolder returns not_writer when rec is held by another live
// Instance, or nil when no live remote holder blocks settling.
func (r *Runner) checkLiveRemoteHolder(ctx context.Context, rec *record.Record) error {
	claim, busy := rec.Holder()
	if !busy || claim.Instance == r.id() {
		return nil
	}
	err := r.checkLiveHolder(ctx, claim, func(holder record.Claim, state store.InstanceState) error {
		return notWriter(holder.Instance, state.Address)
	})
	return storeFailureOf(ctx, err)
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
	writer, early, err := r.settleOnce(ctx, sessionID)
	if err == nil {
		return r.finishSettle(sessionID, writer, early), false, nil
	}
	if errors.Is(err, store.ErrConflict) && !lapsed(err) {
		return false, true, err
	}
	return false, false, storeFailureOf(ctx, notRunIfLapsed(err))
}

// finishSettle drops any stale warm copy and publishes Events written by
// settleOnce, returning true when an open Run was settled.
func (r *Runner) finishSettle(sessionID string, writer *store.Writer, early []core.Event) bool {
	r.dropStaleWarm(sessionID)
	if writer == nil {
		return false
	}
	agent, _ := writer.Record().Get(metaAgent)
	r.publishOpened(writer, early, agent)
	return true
}

// settleOnce tries once to atomically claim, interrupt, and release an open Run
// on sessionID. It returns (nil, nil, nil) with no writes when the loaded
// snapshot no longer has an open Run.
func (r *Runner) settleOnce(ctx context.Context, sessionID string) (*store.Writer, []core.Event, error) {
	name := r.id()
	var early []core.Event
	keep := func(event core.Event) { early = append(early, event) }
	options := []store.WriterOption{
		withGuard(func() error { return r.guardFor(name) }),
		r.settleHolderOption(),
		withPublisher(keep),
		withOnlyRunning(),
		store.WithIdle(),
	}
	mark := r.streamMark()
	writer, err := store.OpenWriter(ctx, r.store.Records, sessionID, name, options...)
	if err == nil && writer != nil {
		r.cutStreams(ctx, sessionID, writer.Record().RecordEpoch(), writer.Record().Head(), mark)
	}
	return writer, early, err
}

// dropStaleWarm drops any cached warm copy for sessionID while holding the
// Session lock, because Settle observed or wrote newer Entries in the store.
func (r *Runner) dropStaleWarm(sessionID string) {
	if entry := r.warm.Take(sessionID); entry != nil {
		r.recaps.drop(sessionID)
		r.unloaded(sessionID, entry.Agent, "taken_over")
	}
}
