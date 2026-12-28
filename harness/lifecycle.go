package harness

import (
	"context"
	"errors"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Shutdown is closed once a Client asks the Daemon to end (RouteShutdown).
func (h *Harness) Shutdown() <-chan struct{} { return h.shutdown }

// Leases counts what keeps the Daemon alive: Clients on RouteEvents, Runs in
// flight, and background tasks running.
func (h *Harness) Leases() contract.Leases {
	leases := contract.Leases{
		Clients:   h.hub.count(),
		Runs:      max(len(h.sessions.admittedIDs()), h.runner.ActiveRuns()),
		Schedules: h.sched.activeCount(),
	}
	if h.cfg.Tasks != nil {
		leases.Tasks = h.cfg.Tasks.Running()
	}
	return leases
}

// Drain admits no new Run, ends the event streams, and waits for the Runs in
// flight, which the Runner stops once its drain timeout passes.
func (h *Harness) Drain(ctx context.Context) error {
	h.beginDrain()
	return errors.Join(h.runner.Drain(ctx), h.sessions.wait(ctx))
}

func (h *Harness) beginDrain() {
	h.sessions.beginDrain()
	h.sched.poke()
	h.streamCancel()
	h.hub.close()
}

// Close stops every Run left (including follow-on Runs), the watch of the
// Sessions, and the Runner, and tells the other Daemons. A second Close returns
// what the first did.
func (h *Harness) Close(ctx context.Context) error {
	h.closeOnce.Do(func() {
		h.beginDrain()
		h.cancel()
		drainDone := h.stopRunnerRuns()
		<-h.watched
		h.letters.Wait()
		h.settler.background.Wait()
		waitErr := h.sessions.wait(ctx)
		h.work.Wait()
		if waitErr == nil {
			select {
			case <-drainDone:
			case <-ctx.Done():
			}
		}
		h.closeErr = errors.Join(waitErr, h.runner.Close(ctx), h.storeAllLeft(ctx))
		// [DATA-LOSS] who hears it looks for reports once, so it is said when the store has all that this Daemon leaves.
		h.sayGone(ctx)
		if h.forwards() && h.cfg.Forward.Client == nil {
			h.forwardClient.CloseIdleConnections()
		}
	})
	return h.closeErr
}

// stopRunnerRuns invokes Runner.Drain with an already-canceled context so any
// follow-on Runs (whose contexts detached from h.ctx) are stopped immediately
// via their handles without blocking Close past its own context deadline.
func (h *Harness) stopRunnerRuns() <-chan struct{} {
	stopCtx, cancelStop := context.WithCancel(context.Background())
	cancelStop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = h.runner.Drain(stopCtx)
	}()
	return done
}

// isDraining reports whether Drain was called.
func (h *Harness) isDraining() bool { return h.sessions.isDraining() || h.runner.Draining() }
