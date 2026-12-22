package harness

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// This file ends a pause: one that is resumed, and one that is over with the work
// of the Session it was asked of or by.

// lift ends the pause name, and each Run it held goes on unless another holds
// it too. It reports whether the pause was in force.
func (h *Harness) lift(ctx context.Context, name string) (bool, error) {
	defer h.pauses.changing.lock(name)()
	return h.liftLocked(ctx, name)
}

// liftLocked is lift for a caller that holds changing.
func (h *Harness) liftLocked(ctx context.Context, name string) (bool, error) {
	runs, held := h.pauses.runsOf(name)
	if err := h.resumeRuns(ctx, name, runs); err != nil {
		// [LIVENESS] the pause stays in force, so that asking again reaches the Runs that are left.
		return true, err
	}
	h.pauses.remove(name)
	if held {
		h.pausesChanged()
	}
	return held, nil
}

// liftClosing lifts the pause name when it is over, and reports whether it was: a
// pause that was asked for since, or lifted, is not touched. One that cannot be
// lifted now is tried again until it is.
func (h *Harness) liftClosing(name string) bool {
	defer h.pauses.changing.lock(name)()
	if !h.pauses.isClosing(name) {
		return false
	}
	if _, err := h.liftLocked(h.ctx, name); err != nil && h.ctx.Err() == nil && h.pauses.beginRetry(name) {
		h.orch.wg.Go(func() { h.retryLift(name) })
	}
	return true
}

// retryLift lifts the pause name, which is over, once what kept it from being
// lifted has passed.
// [LIVENESS] nobody is left to resume the helper that an Agent paused, so it would wait for good.
func (h *Harness) retryLift(name string) {
	for wait := pauseLookFirst; ; wait = min(wait*2, pauseLookMax) {
		select {
		case <-h.ctx.Done():
			return
		case <-time.After(wait):
		}
		if h.liftedAtLast(name) {
			return
		}
	}
}

// liftedAtLast is one try of retryLift, and reports whether it was the last: the
// pause is lifted, or in force anew.
func (h *Harness) liftedAtLast(name string) bool {
	// [CONCURRENCY] held to the end, so a pause that takes this one over and fails has given it back by then.
	defer h.pauses.changing.lock(name)()
	if h.pauses.isClosing(name) {
		if _, err := h.liftLocked(h.ctx, name); err != nil {
			return false
		}
	}
	return h.pauses.endRetry(name)
}

// resumeRuns releases the pause name from each Run of runs, by Session. It
// stops at the first that it cannot reach.
func (h *Harness) resumeRuns(ctx context.Context, name string, runs map[string]models.RunID) error {
	released := false
	for id, run := range runs {
		err := h.release(ctx, name, id, run)
		switch {
		case err == nil:
			released = true
		case released:
			return partlyRun(err)
		default:
			return err
		}
	}
	return nil
}

// release releases the pause name from the Run of the Session id, which is run by
// what is known here. A Run that is over needs none.
func (h *Harness) release(ctx context.Context, name, id string, run models.RunID) error {
	_, err := h.runner.ResumeSession(ctx, id, run, name)
	if !errors.Is(err, host.ErrNoRun) {
		return err
	}
	// [LIVENESS] what is known may be behind, and the Run that is held would then wait for good.
	state, err := h.runner.PauseState(ctx, id)
	if err == nil && slices.Contains(state.Keys, name) {
		_, err = h.runner.ResumeSession(ctx, id, state.RunID, name)
	}
	if errors.Is(err, host.ErrNoRun) {
		return nil
	}
	return err
}

// leavePauses lifts the pauses over, which ended as the Session id went idle, so
// that no helper stays paused with nobody left to resume it.
func (h *Harness) leavePauses(id string, over []string) {
	for _, name := range over {
		if name == personHold(id) && h.cfg.Peers != nil {
			// [LIVENESS] off this goroutine, which ends the Run, since another Daemon may be slow to answer.
			h.orch.wg.Go(func() { h.leaveDesk(id) })
			continue
		}
		h.liftClosing(name)
	}
}
