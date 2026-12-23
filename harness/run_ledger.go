package harness

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// runLedger holds the Run of each Session that is in flight here, from its
// reservation to its end, and what goes with it: the scope of its Session, and
// the letters it leaves for the next Run (run_ledger_pins.go).
// [CONCURRENCY] mu is a leaf: no other lock is taken, no store is read or written, and no release of a pin, a scope or an admission is called, while it is held. It comes after pauses.mu (Harness.endAdmission, addHeld), and after sessionLife, the lock of one Session in settler and titleLocks, in that order: nobody takes one of these with mu held.
// [CONCURRENCY] mu and the mu of factsCache are never held together: no method of the cache is called under mu, and the cache reads runGen alone, which takes no lock.
type runLedger struct {
	mu sync.Mutex
	// inFlight holds the Sessions with a Run admitted here, from its reservation
	// until the Runner releases the admission.
	inFlight map[string]*inFlight
	// lastEnded is the ID of the last Run of each Session that ended.
	lastEnded map[string]models.RunID
	// runGen counts the entries added to inFlight.
	// [CONCURRENCY] it is added to with mu held, in the step that adds the entry, and read without mu, so that prune learns of a new Run while it holds the lock of the cache.
	runGen atomic.Uint64
	// draining refuses every new reservation.
	draining bool
	// wg counts the reservations and the goroutines of the launches.
	wg sync.WaitGroup

	// stops holds the letter of each Session's last Run that was stopped or
	// gone back past.
	stops map[string]stopLetter
	// closed holds the Segments of each Session that closed with no Run in
	// flight, for the letters of its next Run.
	closed map[string][]core.Segment
	// scopeBusy holds a channel for each Session whose scope a Run or a change
	// of the workspace owns here, closed once that lets go of it.
	scopeBusy map[string]chan struct{}
}

func newRunLedger() runLedger {
	return runLedger{
		inFlight:  map[string]*inFlight{},
		lastEnded: map[string]models.RunID{},
		stops:     map[string]stopLetter{},
		closed:    map[string][]core.Segment{},
		scopeBusy: map[string]chan struct{}{},
	}
}

// inFlight is an admitted Run of a Session and any that follow on from it, with
// what they were started with. mu of the runLedger guards it, and it is gone
// when the Runner releases the admission.
type inFlight struct {
	// goes is false between a Run and the one that follows it.
	goes bool
	// run is the Run that goes, empty until the one that was reserved started.
	run models.RunID
	// launched is false until the Runner was handed the Run.
	launched bool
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

// isRunning reports whether a Run of the Session goes, or is about to start.
func (l *runLedger) isRunning(id string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry := l.inFlight[id]
	return entry != nil && entry.goes
}

// isAdmitted reports whether the Session has a Run in flight, be it between two.
func (l *runLedger) isAdmitted(id string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.inFlight[id] != nil
}

// runOf is the Run of the Session that goes: empty when there is none, or when
// it has not started.
func (l *runLedger) runOf(id string) models.RunID {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.runOfLocked(id)
}

// runOfLocked is runOf for a caller that holds mu.
func (l *runLedger) runOfLocked(id string) models.RunID {
	if entry := l.inFlight[id]; entry != nil {
		return entry.run
	}
	return ""
}

// lastEndedOf is the last Run of the Session that ended here, or empty.
func (l *runLedger) lastEndedOf(id string) models.RunID {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lastEnded[id]
}

// goesUntil returns a channel closed when the Run of the Session that goes ends
// or changes state, and nil when none goes.
func (l *runLedger) goesUntil(id string) <-chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	if entry := l.inFlight[id]; entry != nil && entry.goes {
		return entry.changed
	}
	return nil
}

// admittedIDs lists the Sessions with a Run in flight, in no order.
func (l *runLedger) admittedIDs() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Collect(maps.Keys(l.inFlight))
}

// inFlightIDs are the Sessions with a Run in flight here, and the runGen they
// were read at: none was added for as long as it stays the same.
func (l *runLedger) inFlightIDs() (active map[string]bool, gen uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	active = make(map[string]bool, len(l.inFlight))
	for id := range l.inFlight {
		active[id] = true
	}
	return active, l.runGen.Load()
}

// unsettledIDs lists the Sessions with a Run in flight and those whose last Run
// was stopped and has its letter still to be written, sorted.
func (l *runLedger) unsettledIDs() []string {
	l.mu.Lock()
	ids := slices.Collect(maps.Keys(l.inFlight))
	for id, letter := range l.stops {
		select {
		case <-letter.done:
		default:
			ids = append(ids, id)
		}
	}
	l.mu.Unlock()
	slices.Sort(ids)
	return slices.Compact(ids)
}

// count is how many Sessions have a Run in flight.
func (l *runLedger) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.inFlight)
}

// reserve admits a Run of the Session, or refuses it. The reservation counts for
// wait until done.
func (l *runLedger) reserve(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.draining {
		return host.ErrDraining
	}
	if l.inFlight[id] != nil {
		return host.ErrBusy
	}
	l.runGen.Add(1)
	l.inFlight[id] = &inFlight{goes: true, changed: make(chan struct{})}
	l.wg.Add(1)
	return nil
}

// busy reports whether a Run of the Session is in flight here, with a channel
// closed when that changes state or goes. The channel is nil for a reservation
// that has not launched yet.
func (l *runLedger) busy(id string) (wait <-chan struct{}, busy bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry := l.inFlight[id]
	if entry == nil || !entry.launched {
		return nil, entry != nil
	}
	return entry.changed, true
}

// runStarted marks run as the one of the Session that goes, as
// Harness.runStarted says. It returns the Run that ended there before, and
// reports false when it marked nothing.
func (l *runLedger) runStarted(id string, run models.RunID) (before models.RunID, marked bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry := l.inFlight[id]
	if entry == nil || entry.run == run || l.lastEnded[id] == run {
		return "", false
	}
	entry.goes, entry.run, entry.launched = true, run, true
	if entry.remember != nil && entry.remember.run == "" {
		entry.remember.run = run
	}
	entry.tell()
	return l.lastEnded[id], true
}

// runEnded marks run as ended, as Harness.runEnded says.
// [CONCURRENCY] the check of the Run that goes and its clear are one step under mu, so a late run_ended never clears the Run that followed.
func (l *runLedger) runEnded(id string, run models.RunID) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if run != "" {
		l.lastEnded[id] = run
	}
	if entry := l.inFlight[id]; entry != nil && entry.goes && entry.run == run {
		entry.goes, entry.run = false, ""
		entry.tell()
	}
}

// endAdmission ends what is in flight of the Session, wakes who waits for that,
// and reports whether there was anything.
func (l *runLedger) endAdmission(id string) (ended bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry := l.inFlight[id]
	if entry == nil {
		return false
	}
	delete(l.inFlight, id)
	close(entry.changed)
	return true
}

// forget drops what is kept of the Session's past Runs.
func (l *runLedger) forget(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.lastEnded, id)
	delete(l.stops, id)
	delete(l.closed, id)
}

// beginDrain refuses every reservation from now on.
func (l *runLedger) beginDrain() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.draining = true
}

// isDraining reports whether beginDrain was called.
func (l *runLedger) isDraining() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.draining
}

// goRun runs the launch of a Run in a goroutine that wait waits for.
func (l *runLedger) goRun(launch func()) { l.wg.Go(launch) }

// done takes a reservation off what wait waits for. It is called once for each.
func (l *runLedger) done() { l.wg.Done() }

// wait waits for every reservation and the goroutines of the Runs, or for ctx.
func (l *runLedger) wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		l.wg.Wait()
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
