package harness

import (
	"sync"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// sessionBook is what this Instance keeps of each Session in memory, an entry for
// each, under one lock: its facts (session_facts.go), the Run in flight
// (session_runs.go), and what goes with neither (session_marks.go).
// [CONCURRENCY] mu is a leaf: no other lock is taken, no store read or written and no release called under it. The sessionLife, settler.sessions, Harness.storing and pauses.mu come before it.
type sessionBook struct {
	mu      sync.Mutex
	entries map[string]*sessionEntry
	// held is how many entries have facts.
	held int
	// changes numbers the changes made here to the facts.
	changes uint64

	// draining refuses every new reservation.
	draining bool
	// wg counts the reservations and the goroutines of the launches.
	wg sync.WaitGroup
}

// sessionEntry is one Session in the sessionBook. The zero value is a Session
// that nothing is known of, and is not kept.
type sessionEntry struct {
	// facts is nil when none are held.
	facts *heldFacts
	// inFlight is nil while the Session is free.
	inFlight *inFlight
	// aborts counts stop requests that still address this Session.
	aborts int
	// scope is closed once the Run or the change of the workspace that owns the
	// scope of the Session here lets go of it, and nil while nobody does.
	scope chan struct{}
	left  leftBehind
	alone aloneTime

	// settled says that a look since the last Run found nothing in the Record
	// that a stopped Daemon left, and waiting that a retry looks at it until
	// its last holder lapses.
	settled, waiting bool
}

// leftBehind is what past Runs of a Session left for the next.
type leftBehind struct {
	// ended is the last Run that ended here.
	ended models.RunID
	// stop is the letter of the last Run that was stopped or gone back past.
	stop stopLetter
	// closed are the Segments that closed with no Run in flight.
	closed []core.Segment
}

func (l leftBehind) isEmpty() bool {
	return l.ended == "" && l.stop == (stopLetter{}) && len(l.closed) == 0
}

// aloneTime is what a Session did since a person last wrote to it.
type aloneTime struct {
	// woken says that a report or a peer started a Run of it.
	woken bool
	// acts counts what it was started for, or may be, without a person.
	acts int
}

func (e *sessionEntry) isEmpty() bool {
	return e.facts == nil && e.inFlight == nil && e.aborts == 0 && e.scope == nil && e.left.isEmpty() &&
		e.alone == (aloneTime{}) && !e.settled && !e.waiting
}

func newSessionBook() sessionBook {
	return sessionBook{entries: map[string]*sessionEntry{}}
}

// read has visit look at the entry of the Session.
func (b *sessionBook) read(id string, visit func(e *sessionEntry)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	entry := b.entries[id]
	if entry == nil {
		entry = &sessionEntry{}
	}
	visit(entry)
}

// edit has visit change the entry of the Session, which is dropped when nothing
// is left in it.
func (b *sessionBook) edit(id string, visit func(e *sessionEntry)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.editLocked(id, visit)
}

// editLocked is edit for a caller that holds mu.
func (b *sessionBook) editLocked(id string, visit func(e *sessionEntry)) {
	entry := b.entries[id]
	if entry == nil {
		entry = &sessionEntry{}
		b.entries[id] = entry
	}
	had := entry.facts != nil
	visit(entry)
	switch has := entry.facts != nil; {
	case has && !had:
		b.held++
	case had && !has:
		b.held--
	}
	if entry.isEmpty() {
		delete(b.entries, id)
	}
}

// forget drops what is kept of a Session that is gone. A Run in flight, the scope
// and a retry that waits end by themselves.
func (b *sessionBook) forget(id string) {
	b.edit(id, func(e *sessionEntry) { *e = e.running() })
}

// reset takes f for the facts of a Session made anew, and forgets the one that
// had its ID before.
func (b *sessionBook) reset(id string, f facts) {
	b.edit(id, func(e *sessionEntry) {
		*e = e.running()
		e.facts = &heldFacts{facts: f}
	})
}

// running is the entry with what is under way alone.
func (e *sessionEntry) running() sessionEntry {
	return sessionEntry{inFlight: e.inFlight, aborts: e.aborts, scope: e.scope, waiting: e.waiting}
}
