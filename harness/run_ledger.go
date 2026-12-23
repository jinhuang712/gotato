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

// runLedger marks which Run of each Session is in flight here, from the
// reservation of a Run to its end, and keeps what goes with it: its pins, the
// scope of its Session, and the letters it leaves for the next Run
// (run_ledger_pins.go).
// [CONCURRENCY] mu is a leaf: no other lock is taken, no store is read or written, and no release of a pin, a scope or an admission is called, while it is held. It comes after pauses.mu (Harness.endAdmission, addHeld), and after sessionLife, the lock of one Session in settler and titleLocks, in that order: nobody takes one of these with mu held.
// [CONCURRENCY] mu and the mu of factsCache are never held together: no method of the cache is called under mu, and the cache reads runGen alone, which takes no lock.
type runLedger struct {
	mu sync.Mutex
	// running holds each Session with a Run in flight here, with the ID of
	// that Run: empty while a Run the Harness launched has not started.
	running map[string]models.RunID
	// admissions tracks ownership of an admitted Run and any follow-on Runs
	// until the Runner releases the admission.
	admissions map[string]*runAdmission
	// lastEnded is the ID of the last Run of each Session that ended.
	lastEnded map[string]models.RunID
	// ended holds a channel for each Session of running, closed once that Run is
	// no longer in flight.
	ended map[string]chan struct{}
	// runGen counts the entries added to running and admissions.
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
	// mcpPins holds the servers of the Run of each Session.
	mcpPins map[string]*mcpRunPin
	// scopeBusy holds a channel for each Session whose scope a Run or a change
	// of the workspace owns here, closed once that lets go of it.
	scopeBusy map[string]chan struct{}
}

func newRunLedger() runLedger {
	return runLedger{
		running:    map[string]models.RunID{},
		admissions: map[string]*runAdmission{},
		lastEnded:  map[string]models.RunID{},
		ended:      map[string]chan struct{}{},
		stops:      map[string]stopLetter{},
		closed:     map[string][]core.Segment{},
		mcpPins:    map[string]*mcpRunPin{},
		scopeBusy:  map[string]chan struct{}{},
	}
}

// runAdmission tracks an admitted Run and any follow-on Runs that inherit its
// pins until the Runner releases the admission. mu of the runLedger guards it.
type runAdmission struct {
	launched     bool
	workspace    string
	hasWorkspace bool
	// remember says whether the Run rememberRun has the remember tool, once
	// hasRemember is true. rememberRun is empty until the first Run starts.
	remember    bool
	hasRemember bool
	rememberRun models.RunID
	// toldSegment is the number of the last Segment the model was told of, or
	// that the Record held when the Run was admitted (segmentLetterPreparer).
	toldSegment int
	changed     chan struct{}
}

// isRunning reports whether a Run of the Session is in flight.
func (l *runLedger) isRunning(id string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, running := l.running[id]
	return running
}

// isAdmitted reports whether the Session has an active Run admission.
func (l *runLedger) isAdmitted(id string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, admitted := l.admissions[id]
	return admitted
}

// runOf is the Run of the Session in flight: empty when there is none, or when
// it has not started.
func (l *runLedger) runOf(id string) models.RunID {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.running[id]
}

// lastEndedOf is the last Run of the Session that ended here, or empty.
func (l *runLedger) lastEndedOf(id string) models.RunID {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lastEnded[id]
}

// endOf is closed once the Run of the Session in flight is no longer that. It is
// nil when there is none.
func (l *runLedger) endOf(id string) <-chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.ended[id]
}

// runningIDs are the Sessions with a Run in flight.
func (l *runLedger) runningIDs() map[string]bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.runningLocked()
}

func (l *runLedger) runningLocked() map[string]bool {
	ids := make(map[string]bool, len(l.running)+len(l.admissions))
	for id := range l.running {
		ids[id] = true
	}
	return ids
}

// admittedIDs lists the Sessions with an active Run admission, in no order.
func (l *runLedger) admittedIDs() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Collect(maps.Keys(l.admissions))
}

// inFlightIDs are the Sessions with a Run in flight or admitted here, and the
// runGen they were read at: none was added for as long as it stays the same.
func (l *runLedger) inFlightIDs() (active map[string]bool, gen uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	active = l.runningLocked()
	for id := range l.admissions {
		active[id] = true
	}
	return active, l.runGen.Load()
}

// unsettledIDs lists the Sessions of inFlightIDs and those whose last Run was
// stopped and has its letter still to be written, sorted.
func (l *runLedger) unsettledIDs() []string {
	l.mu.Lock()
	ids := slices.Collect(maps.Keys(l.running))
	ids = append(ids, slices.Collect(maps.Keys(l.admissions))...)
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

// count is how many Sessions have a Run in flight or admitted.
func (l *runLedger) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return max(len(l.running), len(l.admissions))
}

// reserve marks a Run admission for the Session as in flight, or refuses it. The
// reservation counts for wait until done.
func (l *runLedger) reserve(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.draining {
		return host.ErrDraining
	}
	if _, busy := l.inFlightLocked(id); busy {
		return host.ErrBusy
	}
	l.runGen.Add(1)
	l.admissions[id] = &runAdmission{changed: make(chan struct{})}
	l.running[id] = ""
	l.ended[id] = make(chan struct{})
	l.wg.Add(1)
	return nil
}

// inFlight reports whether a Run of the Session is in flight here, with a
// channel closed when it changes state or releases. The channel is nil for a
// reservation that has not launched yet.
func (l *runLedger) inFlight(id string) (wait <-chan struct{}, busy bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.inFlightLocked(id)
}

// inFlightLocked is inFlight for a caller that holds mu.
func (l *runLedger) inFlightLocked(id string) (wait <-chan struct{}, busy bool) {
	if admit, ok := l.admissions[id]; ok {
		if admit.launched {
			return admit.changed, true
		}
		return nil, true
	}
	_, running := l.running[id]
	return l.ended[id], running
}

// runStarted marks run as the one in flight of the Session, as
// Harness.runStarted says. It returns the Run that ended there before, and
// reports false when it marked nothing.
func (l *runLedger) runStarted(id string, run models.RunID) (before models.RunID, marked bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	owner, ok := l.running[id]
	switch {
	case l.lastEnded[id] == run, ok && owner == run:
		return "", false
	case !ok:
		l.runGen.Add(1)
		l.ended[id] = make(chan struct{})
	}
	l.running[id] = run
	if admit := l.admissions[id]; admit != nil {
		admit.launched = true
		if admit.rememberRun == "" {
			admit.rememberRun = run
		}
		close(admit.changed)
		admit.changed = make(chan struct{})
	}
	return l.lastEnded[id], true
}

// runEnded marks run as ended, as Harness.runEnded says.
// [CONCURRENCY] the check of the Run in flight and its clear are one step under mu, so a late run_ended never clears the Run that followed.
func (l *runLedger) runEnded(id string, run models.RunID) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if run != "" {
		l.lastEnded[id] = run
	}
	if owner, ok := l.running[id]; ok && owner == run {
		l.clearRunLocked(id)
	}
}

// endAdmission takes back the reservation of the Session and any mark of its
// Run, wakes who waits for them, and reports whether there was one.
func (l *runLedger) endAdmission(id string) (inFlight bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, running := l.running[id]
	l.clearRunLocked(id)
	admit, admitted := l.admissions[id]
	if admitted {
		close(admit.changed)
		delete(l.admissions, id)
	}
	return running || admitted
}

// clearUnadmitted forgets every Run in flight that no admission is held for.
func (l *runLedger) clearUnadmitted() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for id := range l.running {
		if _, admitted := l.admissions[id]; !admitted {
			l.clearRunLocked(id)
		}
	}
}

// clearRunLocked forgets the Run of the Session in flight; the caller holds mu.
func (l *runLedger) clearRunLocked(id string) {
	delete(l.running, id)
	if ended, ok := l.ended[id]; ok {
		close(ended)
		delete(l.ended, id)
	}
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
