package host

import (
	"context"
	"errors"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/host/internal/clock"
)

// drainSettle is what Drain gives the Runs it stopped to notice that. No bound
// of the core says it: a Run whose Model or Tool ignores its ctx has none.
const drainSettle = 5 * time.Second

// drainStopWait is how long Drain waits, after its ctx ended and it stopped the
// Runs, for them to settle and to write their end.
var drainStopWait = drainSettle + writeTimeout

// stopWait returns drainStopWait, or the value a test set.
func (r *Runner) stopWait() time.Duration {
	if r.hooks.drainStop > 0 {
		return r.hooks.drainStop
	}
	return drainStopWait
}

// stopAll stops every admitted Run for the drain: started Runs through their
// live Session, Runs still waiting for a Session lock through their context.
func (r *Runner) stopAll() {
	for _, handle := range r.runs.All() {
		handle.stopForDrain()
	}
}

// Drain stops this Instance in order, so a deploy loses no work:
//
//  1. Draining reports true, so /readyz answers 503, and the Runner admits
//     no new Run and takes no Session over from another Instance
//     (ErrDraining); creating or forking a Session, or writing the metadata of
//     one it held last, activates nothing, so it still works;
//  2. its Liveness row says draining, so every Instance can see it;
//  3. every Run in flight finishes, is saved, and releases its Session; so
//     does every Compact, Notice, SetToolActive and DeleteSession in flight.
//
// Drain waits for the Runs at most Config.DrainTimeout (DefaultDrainTimeout,
// ten seconds, when it is zero), or until ctx ends, whichever comes first.
//
// When that time ends first, the Runs still going are stopped, saved and
// released, and each returns with a Reconnect once every Run of the drain has
// settled; Drain then returns that context's error (context.DeadlineExceeded
// when the timeout ended it). It waits for them no longer than a Run needs to
// settle and write its end, so that a tool that ignores its context cannot hold
// Drain for good; the Run goes on settling in the background, and its Session is
// fenced by the next Claim if it is not saved.
//
// The Runner keeps renewing its row while it drains; call Close afterwards to
// remove it. A signal handler or an endpoint of your own calls Drain.
func (r *Runner) Drain(ctx context.Context) error {
	// The write of the row can take as long as the store does, and a Run admitted
	// meanwhile would start on an Instance that other Instances already see
	// leaving.
	drained, first := r.runs.Drain()
	var markErr error
	if first {
		markErr = r.markDraining(ctx)
	}
	waitCtx := ctx
	if r.drainTimeout > 0 {
		var cancel context.CancelFunc
		waitCtx, cancel = context.WithTimeout(ctx, r.drainTimeout)
		defer cancel()
	}
	var waitErr error
	select {
	case <-drained:
	case <-waitCtx.Done():
		waitErr = waitCtx.Err()
		r.stopAll()
		stopped, cancelStop := clock.After(r.clock, r.stopWait())
		defer cancelStop()
		select {
		case <-drained:
		// [LIVENESS] a Run that ignores its stop would hold Drain for good.
		case <-stopped:
		}
	}
	r.dropAllWarm(core.UnloadWhyDrain)
	r.endStreams()
	return errors.Join(markErr, waitErr)
}

// Close removes this Runner's Liveness row, so other Instances take its
// Sessions over at once instead of waiting for the row to expire, and the
// store keeps nothing of this Instance. Call it after Drain. A closed Runner
// writes nothing more, so its row never comes back. A Run still going fails on
// its next write, and a paused one is stopped. Closing twice is a no-op.
func (r *Runner) Close(ctx context.Context) error {
	// The Instance's stream ends: its subscribers read what is queued, and
	// then io.EOF.
	defer r.feeds.instance.Close()
	// [LIVENESS] a paused Run makes no write that would fail, so it would wait for a resume that never comes; pauseMu lets a pause or a resume in flight end before closed is set and stopPaused looks.
	r.pauseMu.Lock()
	r.closed.Store(true)
	r.pauseMu.Unlock()
	call(r.hooks.closing)
	r.stopPaused()
	// Warm Sessions hold no Claim, so letting them go writes nothing.
	r.warm.Close()
	r.dropAllWarm(core.UnloadWhyClosed)
	r.repairs.stop()
	return r.instance.Close(ctx)
}
