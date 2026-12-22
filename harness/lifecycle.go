package harness

import (
	"context"
	"errors"
	"fmt"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Shutdown is closed once a Client asks the Daemon to end (RouteShutdown).
func (h *Harness) Shutdown() <-chan struct{} { return h.shutdown }

// Leases counts what keeps the Daemon alive: Clients on RouteEvents, Runs in
// flight, and background tasks running.
func (h *Harness) Leases() contract.Leases {
	h.mu.Lock()
	runs := max(len(h.running), len(h.admissions))
	h.mu.Unlock()
	leases := contract.Leases{
		Clients:   h.hub.count(),
		Runs:      max(runs, h.runner.ActiveRuns()),
		Schedules: h.activeSchedules(),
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
	return errors.Join(h.runner.Drain(ctx), h.waitRuns(ctx))
}

func (h *Harness) beginDrain() {
	h.mu.Lock()
	h.draining = true
	h.mu.Unlock()
	if h.orch.sched != nil {
		h.orch.sched.poke()
	}
	h.streamCancel()
	h.hub.close()
}

// Close stops every Run left (including follow-on Runs), the watch of the
// Sessions, and the Runner. A second Close returns what the first did.
func (h *Harness) Close(ctx context.Context) error {
	h.closeOnce.Do(func() {
		h.beginDrain()
		h.cancel()
		drainDone := h.stopRunnerRuns()
		<-h.watched
		h.letters.Wait()
		h.settler.waitBackground()
		waitErr := h.waitRuns(ctx)
		h.orch.wg.Wait()
		if waitErr == nil {
			select {
			case <-drainDone:
			case <-ctx.Done():
			}
		}
		h.closeErr = errors.Join(waitErr, h.runner.Close(ctx), h.storeTitlesLeft(ctx))
		if h.forwardTransport != nil {
			h.forwardTransport.CloseIdleConnections()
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

// waitRuns waits for the goroutines of the Runs, or for ctx.
func (h *Harness) waitRuns(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		h.runs.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		// [LIVENESS] a Run that ignores its stop cannot hold the Harness past ctx.
		return fmt.Errorf("harness: wait for the runs: %w", ctx.Err())
	}
}

// isDraining reports whether Drain was called.
func (h *Harness) isDraining() bool {
	h.mu.Lock()
	draining := h.draining
	h.mu.Unlock()
	return draining || h.runner.Draining()
}
