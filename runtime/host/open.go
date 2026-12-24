package host

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host/internal/clock"
	"github.com/jinhuang712/gotato/runtime/host/internal/warm"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// claim claims a stored Session for this Instance, under the Session's lock. A
// warm copy serves when the store's head is still the copy's. Else the Session
// is loaded: when it runs on another live Instance, claim waits for that Run to
// end, up to Heartbeat.Wait, and then refuses with a busy error that says when to
// retry.
func (r *Runner) claim(ctx context.Context, sessionID string, watch watcher) (*claimed, error) {
	if entry := r.warm.Get(sessionID); entry != nil {
		c, err := r.claimWarm(ctx, entry, watch)
		if c != nil || err != nil {
			return c, err
		}
	}
	return r.claimStored(ctx, sessionID, watch)
}

// claimWarm claims the Session on its warm copy, which it takes out of the
// cache. It returns neither a claim nor an error when the copy is of no use and
// the Session is to be loaded.
func (r *Runner) claimWarm(ctx context.Context, entry *warm.Entry[*warmCopy], watch watcher) (*claimed, error) {
	if current, err := r.checkCopy(ctx, entry); !current {
		return nil, err
	}
	c, err := r.claimCopy(ctx, entry, watch)
	if c != nil && !r.warm.Remove(entry) {
		// The copy reached its TTL during the claim, and its leaving was told.
		c.from = nil
	}
	return c, err
}

// checkCopy reports whether a warm copy is what the store holds, and may be
// claimed under the name this Instance has now. One that is not leaves memory.
// When the store does not say, because the caller gave up, may not see the
// Session, or cannot reach the store, that is the error, and the copy stays: it
// says nothing of the copy, and a caller the store refuses must not drop the
// owner's.
// [LIMITATION] a refusal and a delete both read as not found, so a Session deleted elsewhere stays warm until its TTL.
func (r *Runner) checkCopy(ctx context.Context, entry *warm.Entry[*warmCopy]) (current bool, err error) {
	writer := entry.Value.writer
	if writer.Record().Claim().Instance != r.id() {
		// The copy resumes under the name of a row that expired.
		r.dropCopy(entry, core.UnloadWhyLivenessLapsed)
		return false, nil
	}
	stale, err := writer.Stale(ctx)
	switch {
	case ctx.Err() != nil:
		return false, ctx.Err()
	case err != nil:
		return false, storeFailureOf(ctx, err)
	case stale:
		r.dropCopy(entry, core.UnloadWhyTakenOver)
		return false, nil
	}
	return true, nil
}

// claimCopy claims the Session of a warm copy again, with a write on the copy
// where it lies in the cache. Only a write that lost the race to another
// Instance leaves the Session to be loaded, with neither a claim nor an error.
// Any other failure is the caller's, as it is for a Session that was never warm.
func (r *Runner) claimCopy(ctx context.Context, entry *warm.Entry[*warmCopy], watch watcher) (*claimed, error) {
	writer := entry.Value.writer
	c, err := r.take(ctx, writer, claimWhyOf(writer.Record()), watch)
	switch {
	case err == nil:
		c.from = entry
		return c, nil
	case writer.Failed() == nil:
		// Nothing was written, so the copy is as good as it was.
		return nil, err
	case lostRace(err):
		r.dropCopy(entry, core.UnloadWhyTakenOver)
		return nil, nil
	}
	r.dropCopy(entry, core.UnloadWhyFailed)
	return nil, err
}

// claimStored claims a Session it loads, and waits while another live Instance
// is using it. A conflict means that another Instance claimed or wrote first:
// it looks again, as for a busy holder.
func (r *Runner) claimStored(ctx context.Context, sessionID string, watch watcher) (*claimed, error) {
	if err := r.live(ctx); err != nil {
		return nil, err
	}
	wait := openWait{deadline: r.clock.Now().Add(r.heartbeat.Wait), pause: openFirstPause}
	for {
		c, err := r.claimOnce(ctx, sessionID, wait, watch)
		if !errors.Is(err, errHolderBusy) && (!errors.Is(err, store.ErrConflict) || lapsed(err)) {
			return c, storeFailureOf(ctx, err)
		}
		if err := r.waitToOpen(ctx, sessionID, &wait); err != nil {
			return nil, err
		}
	}
}

// claimOnce loads the Session and claims it, unless its holder is alive and
// using it: then it fails with errHolderBusy.
func (r *Runner) claimOnce(ctx context.Context, sessionID string, wait openWait, watch watcher) (*claimed, error) {
	writer, err := r.loadToClaim(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	user, err := r.userToYieldTo(ctx, writer.Record())
	if err != nil {
		return nil, err
	}
	if user != nil {
		return nil, errHolderBusy
	}
	why := claimWhyOf(writer.Record())
	if wait.waited {
		why = core.ClaimWhyWaited
	}
	return r.take(ctx, writer, why, watch)
}

// loadToClaim loads a Session for this Instance to look at and then claim.
func (r *Runner) loadToClaim(ctx context.Context, sessionID string) (*store.Writer, error) {
	name := r.id()
	return loadWriter(ctx, r.store.Records, sessionID, name, r.guarded(name))
}

// userToYieldTo returns the live Instance that is using the Session rec holds,
// and nil when this one may take the Session: also from a holder that is
// draining, whose Run is about to be saved and released. A draining Runner takes
// no Session over.
func (r *Runner) userToYieldTo(ctx context.Context, rec *record.Record) (*store.InstanceState, error) {
	if holder, _ := rec.Holder(); holder.Instance != r.id() && r.Draining() {
		return nil, ErrDraining
	}
	return r.userElsewhere(ctx, rec)
}

// userElsewhere returns the other live Instance that is using the Session rec
// holds, nil when there is none.
func (r *Runner) userElsewhere(ctx context.Context, rec *record.Record) (*store.InstanceState, error) {
	holder, busy := rec.Holder()
	if !busy || holder.Instance == "" || holder.Instance == r.id() {
		return nil, nil
	}
	state, err := r.store.Liveness.Instance(ctx, holder.Instance)
	if err != nil || !state.Alive {
		return nil, err
	}
	state.ID = holder.Instance
	return &state, nil
}

const (
	// openFirstPause is claimStored's first pause before it looks again at a Session
	// another Instance holds; each pause grows by openPauseGrowth, up to
	// openMaxPause.
	openFirstPause = 20 * time.Millisecond
	// openMaxPause is the longest pause of claimStored between two looks.
	openMaxPause = 500 * time.Millisecond
	// openPauseGrowth is the factor by which each pause outgrows the last.
	openPauseGrowth = 2
)

// openWait is where claimStored stands in its wait for a Session another Instance
// holds: when it gives up, its next pause and whether it waited already.
type openWait struct {
	deadline time.Time
	pause    time.Duration
	waited   bool
}

// waitToOpen waits before claimStored looks again, or refuses with busy once the
// wait is past its deadline.
func (r *Runner) waitToOpen(ctx context.Context, sessionID string, wait *openWait) error {
	remaining := wait.deadline.Sub(r.clock.Now())
	if remaining <= 0 {
		r.announce(RunRejected{Header: sessionHeader(sessionID), Why: RunRejectedWhyBusyElsewhere}, "")
		return busyElsewhere(r.heartbeat.Wait)
	}
	if !wait.waited {
		r.announce(RunWaiting{Header: sessionHeader(sessionID), Why: RunWaitingWhyBusyElsewhere}, "")
	}
	wait.waited = true
	if err := clock.Sleep(ctx, r.clock, min(wait.pause, remaining)); err != nil {
		return err
	}
	wait.pause = min(wait.pause*openPauseGrowth, openMaxPause)
	return nil
}

// busyElsewhere refuses a Run on a Session that is running on another
// Instance. It wraps ErrBusy, so errors.Is matches it, and says when to retry.
func busyElsewhere(retryAfter time.Duration) error {
	busy := models.ErrorOf(models.CodeBusy, "host: the session is running on another instance")
	busy.Cause = ErrBusy
	busy.Details = map[string]string{detailRetryAfterMS: strconv.FormatInt(retryAfter.Milliseconds(), 10)}
	return busy
}

// lostRace reports a write refused because another Instance wrote the Record,
// or deleted it, first. A write this Instance's own Liveness row refused is
// not one.
func lostRace(err error) bool {
	return !lapsed(err) && (errors.Is(err, store.ErrConflict) || errors.Is(err, record.ErrNotFound))
}
