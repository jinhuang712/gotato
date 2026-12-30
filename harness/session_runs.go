package harness

import (
	"context"
	"fmt"
	"slices"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// inFlight is an admitted Run of a Session and any that follow on from it, with
// what they were started with. mu of the sessionBook guards it, and it is gone
// when the Runner releases the admission.
type inFlight struct {
	// goes is false between a Run and the one that follows it.
	goes bool
	// run is the Run that goes, empty until the one that was reserved started.
	run models.RunID
	// launched is false until the Runner has the Run, which is only reserved
	// before.
	launched bool
	// stopped says who stopped the Run before it started, and is nil otherwise.
	// stopStart ends the ctx its start works with, and is nil until startUnder.
	stopped   *models.RuntimeError
	stopStart context.CancelCauseFunc
	// changed is closed when the entry changes state or goes, and is then
	// another.
	changed chan struct{}

	// workspace is where the Run works, empty until it is known.
	workspace string
	// remember is nil until it is known whether the Run has the remember tool.
	remember *rememberPin
	// mcp holds the servers of the Run, or is nil with none.
	mcp *mcpRunPin
	// toldSegment is the number of the last Segment the model was told of, or
	// that the Record held when the Run was admitted (segmentLetterPreparer).
	toldSegment int
	// prefix is what the requests of the Run open with, or nil until pinPrefix.
	prefix *runPrefix
}

// rememberPin says whether the Run has the remember tool. run is empty until the
// first Run starts.
type rememberPin struct {
	on  bool
	run models.RunID
}

// tell wakes who waits for the entry to change; the caller holds mu.
func (f *inFlight) tell() {
	close(f.changed)
	f.changed = make(chan struct{})
}

// withRun has visit read or change what is in flight of the Session, and reports
// false when that is nothing.
// [CONCURRENCY] visit runs under mu: it takes no lock and reads no file or store.
func (b *sessionBook) withRun(id string, visit func(*inFlight)) (admitted bool) {
	b.read(id, func(e *sessionEntry) {
		if admitted = e.inFlight != nil; admitted {
			visit(e.inFlight)
		}
	})
	return admitted
}

// isRunning reports whether a Run of the Session goes, or is about to start.
func (b *sessionBook) isRunning(id string) (goes bool) {
	b.withRun(id, func(run *inFlight) { goes = run.goes })
	return goes
}

// isAdmitted reports whether the Session has a Run in flight, be it between two.
func (b *sessionBook) isAdmitted(id string) bool {
	return b.withRun(id, func(*inFlight) {})
}

// runOf is the Run of the Session that goes: empty when there is none, or when
// it has not started.
func (b *sessionBook) runOf(id string) (run models.RunID) {
	b.withRun(id, func(entry *inFlight) { run = entry.run })
	return run
}

// lastEndedOf is the last Run of the Session that ended here, or empty.
func (b *sessionBook) lastEndedOf(id string) (run models.RunID) {
	b.read(id, func(e *sessionEntry) { run = e.left.ended })
	return run
}

// untilChange returns a channel closed when what is in flight of the Session
// changes state or goes, and nil when that is nothing.
func (b *sessionBook) untilChange(id string) (changed <-chan struct{}) {
	b.withRun(id, func(run *inFlight) { changed = run.changed })
	return changed
}

// admittedIDs lists the Sessions with a Run in flight, sorted.
func (b *sessionBook) admittedIDs() []string {
	return b.idsOf(func(e *sessionEntry) bool { return e.inFlight != nil })
}

// unfinishedIDs lists the Sessions with a Run in flight and those whose last Run
// was stopped and has its letter still to be written, sorted.
func (b *sessionBook) unfinishedIDs() []string {
	return b.idsOf(func(e *sessionEntry) bool { return e.inFlight != nil || e.left.stop.isBeingWritten() })
}

// idsOf lists the Sessions whose entries match says to, sorted.
func (b *sessionBook) idsOf(match func(*sessionEntry) bool) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var ids []string
	for id, entry := range b.entries {
		if match(entry) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// beginAbort keeps the next Run out until this stop has finished. No lock
// is held while persisting the stop or asking the Runner to cancel.
func (b *sessionBook) beginAbort(id string) func() {
	b.edit(id, func(e *sessionEntry) { e.aborts++ })
	return func() { b.edit(id, func(e *sessionEntry) { e.aborts-- }) }
}

// reserve admits a Run of the Session, or refuses it. The reservation counts for
// wait until done.
func (b *sessionBook) reserve(id string) (refusal error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.draining {
		return host.ErrDraining
	}
	b.editLocked(id, func(e *sessionEntry) {
		// [CONCURRENCY] a stop still writing the previous Run's metadata must not cancel a new Run.
		if e.aborts > 0 {
			refusal = host.ErrBusy
			return
		}
		if e.inFlight != nil {
			refusal = errRunInFlight
			return
		}
		e.inFlight = &inFlight{goes: true, changed: make(chan struct{})}
		b.wg.Add(1)
	})
	return refusal
}

// startUnder returns the ctx that the start of the Session's reserved Run works
// with: ctx, which a stop of the reservation ends too, with the stop as its
// cause.
func (b *sessionBook) startUnder(ctx context.Context, id string) (context.Context, context.CancelFunc) {
	ctx, stop := context.WithCancelCause(ctx)
	b.withRun(id, func(run *inFlight) {
		run.stopStart = stop
		if run.stopped != nil {
			stop(run.stopped)
		}
	})
	return ctx, func() { stop(nil) }
}

// noteStop notes why the Session's Run is stopped, unless that started, and
// ends the ctx of its start. It reports whether that stopped the Run, which is
// only reserved then: one that the Runner has is the Runner's to stop too.
func (b *sessionBook) noteStop(id string, why *models.RuntimeError) (stopped bool) {
	b.withRun(id, func(run *inFlight) {
		stopped = !run.launched
		if run.run != "" || run.stopped != nil {
			return
		}
		run.stopped = why
		if run.stopStart != nil {
			run.stopStart(why)
		}
	})
	return stopped
}

// handOver marks the Session's reserved Run as the Runner's, or refuses it with
// the stop that reached the reservation.
// [CONCURRENCY] both are one step under mu, so a stop meets either the reservation or the Run.
func (b *sessionBook) handOver(id string) error {
	var stopped *models.RuntimeError
	b.withRun(id, func(run *inFlight) {
		if stopped = run.stopped; stopped == nil {
			run.launched = true
			run.tell()
		}
	})
	if stopped != nil {
		return stopped
	}
	return nil
}

// awaitLaunch waits while a Run of the Session is only reserved, and reports
// whether the Runner has one then. It fails with the stop that ended the
// reservation, and with the error of ctx.
func (b *sessionBook) awaitLaunch(ctx context.Context, id string) (launched bool, err error) {
	for {
		var waited *inFlight
		var changed <-chan struct{}
		b.withRun(id, func(run *inFlight) {
			if launched = run.launched; !launched {
				waited, changed = run, run.changed
			}
		})
		if waited == nil {
			return launched, nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return false, fmt.Errorf("harness: wait for the start of a run: %w", ctx.Err())
		}
		if stopped := b.stopOf(waited); stopped != nil {
			// [CONTRACT] a stop drops what waits for the Run it ends, and a message of before starts none after it.
			return false, stopped
		}
	}
}

// stopOf is the stop that reached run before it started, or nil.
func (b *sessionBook) stopOf(run *inFlight) *models.RuntimeError {
	b.mu.Lock()
	defer b.mu.Unlock()
	return run.stopped
}

// busy reports whether a Run of the Session is in flight here, with a channel
// closed when that changes state or goes. The channel is nil for a reservation
// that has not launched yet.
func (b *sessionBook) busy(id string) (wait <-chan struct{}, busy bool) {
	busy = b.withRun(id, func(run *inFlight) {
		if run.launched {
			wait = run.changed
		}
	})
	return wait, busy
}

// runStarted marks run as the one of the Session that goes, as
// Harness.runStarted says. It returns the Run that ended there before, and
// reports false when it marked nothing.
func (b *sessionBook) runStarted(id string, run models.RunID) (before models.RunID, marked bool) {
	b.read(id, func(e *sessionEntry) {
		entry := e.inFlight
		if entry == nil || entry.run == run || e.left.ended == run {
			return
		}
		entry.goes, entry.run, entry.launched = true, run, true
		if entry.remember != nil && entry.remember.run == "" {
			entry.remember.run = run
		}
		entry.tell()
		before, marked = e.left.ended, true
	})
	return before, marked
}

// runEnded marks run as ended, as Harness.runEnded says.
// [CONCURRENCY] the check of the Run that goes and its clear are one step under mu, so a late run_ended never clears the Run that followed.
func (b *sessionBook) runEnded(id string, run models.RunID) {
	b.edit(id, func(e *sessionEntry) {
		if run != "" {
			e.left.ended = run
		}
		if entry := e.inFlight; entry != nil && entry.goes && entry.run == run {
			entry.goes, entry.run = false, ""
			entry.tell()
		}
	})
}

// endAdmission ends what is in flight of the Session, wakes who waits for that,
// and reports whether there was anything.
func (b *sessionBook) endAdmission(id string) (ended bool) {
	b.edit(id, func(e *sessionEntry) {
		// [DATA-LOSS] a Run may have ended without its run_ended stored, as when this Daemon's name lapsed under it, so what a look found before or during it holds no more.
		e.settled = false
		if ended = e.inFlight != nil; ended {
			close(e.inFlight.changed)
			e.inFlight = nil
		}
	})
	return ended
}

// beginDrain refuses every reservation from now on.
func (b *sessionBook) beginDrain() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.draining = true
}

// isDraining reports whether beginDrain was called.
func (b *sessionBook) isDraining() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.draining
}

// goRun runs the launch of a Run in a goroutine that wait waits for.
func (b *sessionBook) goRun(launch func()) { b.wg.Go(launch) }

// done takes a reservation off what wait waits for. It is called once for each.
func (b *sessionBook) done() { b.wg.Done() }

// wait waits for every reservation and the goroutines of the Runs, or for ctx.
func (b *sessionBook) wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		b.wg.Wait()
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
