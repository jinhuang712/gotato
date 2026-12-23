package host

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/host/internal/clock"
	"github.com/jinhuang712/gotato/runtime/host/internal/warm"
	"github.com/jinhuang712/gotato/runtime/store"
)

// holderCheck runs before this Runner claims a Session another Instance
// holds. A draining Runner takes no Session over. Otherwise it takes the
// Session over unless the holder is alive and using it; a holder that is
// draining is waited for too, since its Run is about to be saved and released.
func (r *Runner) holderCheck(ctx context.Context, holder record.Claim, busy bool) error {
	if r.Draining() {
		return ErrDraining
	}
	if !busy {
		return nil
	}
	return r.checkLiveHolder(ctx, holder, func(record.Claim, store.InstanceState) error {
		return errHolderBusy
	})
}

// checkLiveHolder checks whether holder's Liveness row is still alive, calling
// onAlive to build the refusal error when it is.
func (r *Runner) checkLiveHolder(ctx context.Context, holder record.Claim, onAlive func(record.Claim, store.InstanceState) error) error {
	if holder.Instance == "" {
		return nil
	}
	state, err := r.store.Liveness.Instance(ctx, holder.Instance)
	if err != nil {
		return err
	}
	if state.Alive {
		return onAlive(holder, state)
	}
	return nil
}

// settleHolderOption returns the holder check option for Settle: another live
// holder fails with not_writer carrying its advertised address.
func (r *Runner) settleHolderOption() store.WriterOption {
	return withHolderCheck(func(ctx context.Context, holder record.Claim, busy bool) error {
		if r.Draining() {
			return ErrDraining
		}
		if !busy {
			return nil
		}
		return r.checkLiveHolder(ctx, holder, func(claim record.Claim, state store.InstanceState) error {
			return notWriter(claim.Instance, state.Address)
		})
	})
}

// create writes a new Session's Record as this Runner's Instance. A draining
// Runner creates one too: creating writes the store and activates nothing. The
// Events it writes go to the new Record's Feed, if this Instance has one, and
// to the Instance's otherwise, with agent's name.
func (r *Runner) create(ctx context.Context, s *record.Record, agent string, options ...store.WriterOption) (*store.Writer, error) {
	if err := r.live(ctx); err != nil {
		return nil, err
	}
	name := r.id()
	mark := r.streamMark()
	publish := r.publisher(feedKey{s.ID(), s.RecordEpoch()}, agent)
	options = append([]store.WriterOption{withGuard(func() error { return r.guardFor(name) }), withPublisher(publish)}, options...)
	writer, err := store.CreateWriter(ctx, r.store.Records, s, name, options...)
	if errors.Is(err, store.ErrExists) {
		return nil, ErrSessionExists
	}
	if err == nil {
		r.cutStreams(ctx, s.ID(), s.RecordEpoch(), s.Head(), mark)
	}
	return writer, storeFailureOf(ctx, notRunIfLapsed(err))
}

// open opens a stored Session for writing as this Runner's Instance. When the
// Session runs on another live Instance, it waits for that Run to end, up to
// Heartbeat.Wait, and then refuses with a busy error that says when to retry.
//
// The Events the open writes, a claim among them, are not published: open
// returns them, for the caller to publish to the Feed of the Record it opened,
// whose epoch only the load tells (publishOpened). The caller sets the
// Writer's publisher before it writes again.
func (r *Runner) open(ctx context.Context, sessionID string) (*store.Writer, []core.Event, error) {
	if err := r.live(ctx); err != nil {
		return nil, nil, err
	}
	wait := openWait{deadline: r.clock.Now().Add(r.heartbeat.Wait), pause: openFirstPause}
	for {
		writer, early, err := r.openOnce(ctx, sessionID, wait)
		if err == nil {
			return writer, early, nil
		}
		if err := r.openFailure(ctx, sessionID, err); err != nil {
			return nil, nil, err
		}
		if err := r.waitToOpen(ctx, sessionID, &wait); err != nil {
			return nil, nil, err
		}
	}
}

const (
	// openFirstPause is open's first pause before it looks again at a Session
	// another Instance holds; each pause grows by openPauseGrowth, up to
	// openMaxPause.
	openFirstPause = 20 * time.Millisecond
	// openMaxPause is the longest pause of open between two looks.
	openMaxPause = 500 * time.Millisecond
	// openPauseGrowth is the factor by which each pause outgrows the last.
	openPauseGrowth = 2
)

// openWait is where open stands in its wait for a Session another Instance
// holds: when it gives up, its next pause and whether it waited already.
type openWait struct {
	deadline time.Time
	pause    time.Duration
	waited   bool
}

// openOnce tries once to open a stored Session for writing, and returns the
// Events the open wrote.
func (r *Runner) openOnce(ctx context.Context, sessionID string, wait openWait) (*store.Writer, []core.Event, error) {
	name := r.id()
	var early []core.Event
	keep := func(event core.Event) { early = append(early, event) }
	options := []store.WriterOption{withGuard(func() error { return r.guardFor(name) }), withHolderCheck(r.holderCheck), withPublisher(keep)}
	if wait.waited {
		options = append(options, withWaited())
	}
	mark := r.streamMark()
	writer, err := store.OpenWriter(ctx, r.store.Records, sessionID, name, options...)
	// A conflict here means another Instance claimed or wrote first:
	// look again, as for a busy holder.
	if err == nil {
		r.cutStreams(ctx, sessionID, writer.Record().RecordEpoch(), writer.Record().Head(), mark)
		return writer, early, nil
	}
	return nil, nil, err
}

// openFailure is the error of a failed open, or nil when the Session is busy
// on another Instance, or was claimed or written first, and open looks again.
func (r *Runner) openFailure(ctx context.Context, sessionID string, err error) error {
	if (!errors.Is(err, errHolderBusy) && !errors.Is(err, store.ErrConflict)) || lapsed(err) {
		if models.IsCode(err, models.CodeStoreFailure) {
			// [LIVENESS] a Claim that landed with no Writer would hold the Session busy under this Instance for good.
			r.markUnreleased(sessionID)
		}
		return storeFailureOf(ctx, notRunIfLapsed(err))
	}
	return nil
}

// waitToOpen waits before open looks again, or refuses with busy once the
// wait is past its deadline.
func (r *Runner) waitToOpen(ctx context.Context, sessionID string, wait *openWait) error {
	remaining := wait.deadline.Sub(r.clock.Now())
	if remaining <= 0 {
		r.notice(RunRejected{Header: core.NewHeader(models.SessionID(sessionID), "", 0), Why: "busy_elsewhere"}, "")
		return busyElsewhere(r.heartbeat.Wait)
	}
	if !wait.waited {
		r.notice(RunWaiting{Header: core.NewHeader(models.SessionID(sessionID), "", 0), Why: "busy_elsewhere"}, "")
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

// acquire gives the caller the Writer of a Session it is about to use, under
// the Session lock. A warm copy is used when the store's head is still the
// copy's, claiming the Session again with a write; when another Instance
// wrote the Record, the copy is dropped and the Session is loaded from the
// store, as for a Session that was never warm. before is set only when the
// copy was used, so the Session was not loaded: it holds the Writer's counts of
// its work with the store before the claim, which a copy that has written for
// earlier Runs needs to count this Run's writes alone. The Events the claim
// wrote come back for the caller to publish, as open returns them.
func (r *Runner) acquire(ctx context.Context, sessionID string) (writer *store.Writer, early []core.Event, before *store.WriteStats, err error) {
	if entry := r.warm.Take(sessionID); entry != nil {
		writer, early, before, err = r.acquireWarm(ctx, sessionID, entry)
		if writer != nil || err != nil {
			return writer, early, before, err
		}
	}
	writer, early, err = r.open(ctx, sessionID)
	return writer, early, nil, err
}

// acquireWarm is acquire with the warm copy entry: the copy's Writer, claimed
// again, or the error of the Run, or no Writer and no error when the copy is
// of no use and the Session is loaded from the store.
func (r *Runner) acquireWarm(ctx context.Context, sessionID string, entry *warm.Entry[*warmCopy]) (*store.Writer, []core.Event, *store.WriteStats, error) {
	kept := entry.Value
	w := kept.writer
	stale, staleErr := w.Stale(ctx)
	switch {
	case ctx.Err() != nil:
		// The caller gave up before the copy was judged: the copy is
		// untouched and still good, so it stays warm for the next Run.
		r.keepWarm(w, kept.spec)
		return nil, nil, nil, ctx.Err()
	case errors.Is(staleErr, record.ErrNotFound):
		// The store does not show the Session to this caller: it is
		// deleted, or the caller is refused. A refused caller must not
		// drop the owner's copy; the copy ages out by its TTL.
		// [LIMITATION] a refusal and a delete both read as not found, so a Session deleted elsewhere stays warm until its TTL.
		r.keepWarm(w, kept.spec)
		return nil, nil, nil, storeFailureOf(ctx, notRunIfLapsed(staleErr))
	case staleErr == nil && !stale:
		if err := r.live(ctx); err != nil {
			r.unloaded(sessionID, entry.Agent, core.UnloadWhyLivenessLapsed)
			return nil, nil, nil, err
		}
		base := w.Stats()
		var claimed []core.Event
		setPublisher(w, func(event core.Event) { claimed = append(claimed, event) })
		err := resume(ctx, w)
		if err == nil {
			return w, claimed, &base, nil
		}
		// Only a write that lost the race to another Instance falls back
		// to a load. Any other failure is the Run's, as it is for a Session
		// that was never warm.
		if !lostRace(err) {
			// The claim may have been written, and the Writer stopped.
			r.settle(w, err)
			r.noteFailure(err, sessionID, entry.Agent)
			r.unloaded(sessionID, entry.Agent, core.UnloadWhyFailed)
			return nil, nil, nil, err
		}
	}
	// Another Instance wrote the Record, or deleted it, or the copy
	// could not claim: the copy is of no use.
	r.unloaded(sessionID, entry.Agent, core.UnloadWhyTakenOver)
	return nil, nil, nil, nil
}

// lostRace reports a write refused because another Instance wrote the Record,
// or deleted it, first. A write this Instance's own Liveness row refused is
// not one.
func lostRace(err error) bool {
	return !lapsed(err) && (errors.Is(err, store.ErrConflict) || errors.Is(err, record.ErrNotFound))
}
