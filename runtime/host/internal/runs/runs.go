// Package runs is the table of the Runs an Instance has admitted: which
// Sessions they are on, how many there are, and the wait of a drain.
//
// A Table is generic over the handle of a Run, which it only stores and
// hands back; what a handle can do is the Runner's. It holds one lock, mu,
// and admission, registration and the counts all happen under it, so a limit
// counts a Run the moment it is admitted and Drain never misses one.
//
// Lock order: runs, then warm. Admit and Victim ask the warm cache while they
// hold the table's lock; nothing in warm calls into the table. The Admitter's
// decision is made under the table's lock too, so its Counts and the Run it
// admits are one step: an Admitter must not block or call the Runner.
package runs

import (
	"errors"
	"slices"
	"sync"

	"github.com/jinhuang712/gotato/runtime/host/internal/warm"
)

// ErrDraining refuses a Run because the Instance drains.
var ErrDraining = errors.New("runs: draining")

// ErrOverloaded refuses a Run that would activate a Session past the memory
// bound when no warm copy can give room.
var ErrOverloaded = errors.New("runs: at the limit of active sessions")

// Counts is what an Instance holds, as the table sees it.
type Counts struct {
	// ActiveRuns is the Runs admitted, and ActiveSessions the Sessions they
	// are on, each counted once. WarmSessions is the idle copies.
	ActiveRuns     int
	ActiveSessions int
	WarmSessions   int
}

// Memory is the bound on the Sessions an Instance keeps, with the cache whose
// copies count toward it.
type Memory[V any] struct {
	// MaxSessions is the hard limit on the Sessions the Instance keeps: those
	// with an admitted Run and the warm ones without. Zero means no limit.
	MaxSessions int
	Cache       *warm.Cache[V]
}

// Table is the admitted Runs of one Instance.
type Table[H comparable, V any] struct {
	mu       sync.Mutex
	handles  map[string][]H
	inflight int
	// inside counts the callers that take or hold a Session lock, Runs among
	// them: Compact, Notice, SetToolActive and DeleteSession hold a Claim without
	// being admitted as Runs, and a drain waits for them too.
	inside int
	// drained is made by the first Drain, and the table refuses new Runs from
	// then on. It is closed once every Run admitted before has settled and
	// released its Session.
	drained chan struct{}
	idle    *sync.Cond
}

// New returns an empty table.
func New[H comparable, V any]() *Table[H, V] {
	t := &Table[H, V]{handles: map[string][]H{}}
	t.idle = sync.NewCond(&t.mu)
	return t
}

// Admit is one pass of admission for the Run h on session id ("" for a Run
// that creates one), under the table's lock, in this order:
//
//  1. a draining Instance refuses (ErrDraining);
//  2. the memory bound: a Run that would activate a Session past
//     mem.MaxSessions is refused (ErrOverloaded), unless a warm copy can be
//     evicted to make room, in which case Admit registers nothing and returns
//     that copy, for the caller to drop and Admit again;
//  3. decide, the Admitter's policy, is given the Instance's counts and may
//     refuse; its release is returned for the caller to run when the Run ends.
//
// Only then is the Run registered and counted. decide may be nil.
func (t *Table[H, V]) Admit(h H, id string, mem Memory[V], decide func(Counts) (release func(), err error)) (victim *warm.Entry[V], release func(), err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.drained != nil {
		return nil, nil, ErrDraining
	}
	if victim, err = t.boundLocked(id, mem); victim != nil || err != nil {
		return victim, nil, err
	}
	if decide != nil {
		if release, err = decide(t.countsLocked(mem.Cache)); err != nil {
			return nil, nil, err
		}
	}
	t.inflight++
	t.handles[id] = append(t.handles[id], h)
	return nil, release, nil
}

// boundLocked applies the memory bound to a Run on session id: it returns the
// warm copy to evict, or ErrOverloaded when none can be, or neither when the
// Run fits. The caller holds the lock.
func (t *Table[H, V]) boundLocked(id string, mem Memory[V]) (*warm.Entry[V], error) {
	if mem.MaxSessions <= 0 {
		return nil, nil
	}
	loaded := id != "" && (t.busyLocked(id) || mem.Cache.Get(id) != nil)
	if loaded || t.liveLocked(mem.Cache) < mem.MaxSessions {
		return nil, nil
	}
	if victim := mem.Cache.Victim(t.busyLocked); victim != nil {
		return victim, nil
	}
	return nil, ErrOverloaded
}

// countsLocked is the Instance's counts, as the Admitter is given them. The
// caller holds the lock.
func (t *Table[H, V]) countsLocked(cache *warm.Cache[V]) Counts {
	return Counts{ActiveRuns: t.inflight, ActiveSessions: t.activeLocked(), WarmSessions: cache.Len()}
}

// busyLocked says a Session has an admitted Run. The caller holds the lock.
func (t *Table[H, V]) busyLocked(id string) bool { return len(t.handles[id]) > 0 }

// liveLocked counts the Sessions the Instance keeps: those with an admitted
// Run, and the warm ones without.
func (t *Table[H, V]) liveLocked(cache *warm.Cache[V]) int {
	return t.activeLocked() + cache.Idle(t.busyLocked)
}

// activeLocked counts the Sessions with an admitted Run. Runs that create a
// Session have no ID yet, and each counts as one Session of its own.
func (t *Table[H, V]) activeLocked() int {
	n := len(t.handles)
	if fresh := len(t.handles[""]); fresh > 1 {
		n += fresh - 1
	}
	return n
}

// Victim returns the warm copy to evict when the cache holds more than limit
// (a negative limit is none), skipping the Sessions with an admitted Run, or
// nil.
func (t *Table[H, V]) Victim(cache *warm.Cache[V], limit int) *warm.Entry[V] {
	if limit < 0 {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if cache.Len() <= limit {
		return nil
	}
	return cache.Victim(t.busyLocked)
}

// Done ends the count of one admitted Run, after the Run has released its
// Session.
func (t *Table[H, V]) Done() {
	t.mu.Lock()
	t.inflight--
	if t.inflight == 0 {
		t.idle.Broadcast()
	}
	t.mu.Unlock()
}

// Enter counts a caller that takes, or waits for, a Session lock, until it calls
// leave. A drain waits until none is left.
func (t *Table[H, V]) Enter() (leave func()) {
	t.mu.Lock()
	t.inside++
	t.mu.Unlock()
	return func() {
		t.mu.Lock()
		t.inside--
		if t.inside == 0 {
			t.idle.Broadcast()
		}
		t.mu.Unlock()
	}
}

// Of returns the Runs admitted on session id.
func (t *Table[H, V]) Of(id string) []H {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.handles[id])
}

// All returns every admitted Run.
func (t *Table[H, V]) All() []H {
	t.mu.Lock()
	defer t.mu.Unlock()
	var all []H
	for _, list := range t.handles {
		all = append(all, list...)
	}
	return all
}

// Move re-registers h from session from to session to: a Run is admitted
// before its Session is loaded or created, so the ID it turned out to own is
// attached afterwards.
func (t *Table[H, V]) Move(h H, from, to string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if from == to {
		return
	}
	t.removeLocked(h, from)
	t.handles[to] = append(t.handles[to], h)
}

// Remove unregisters h from session id.
func (t *Table[H, V]) Remove(h H, id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.removeLocked(h, id)
}

func (t *Table[H, V]) removeLocked(h H, id string) {
	left := slices.DeleteFunc(t.handles[id], func(other H) bool { return other == h })
	if len(left) == 0 {
		delete(t.handles, id)
	} else {
		t.handles[id] = left
	}
}

// ActiveRuns is the number of Runs admitted.
func (t *Table[H, V]) ActiveRuns() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.inflight
}

// ActiveSessions is the number of Sessions with an admitted Run.
func (t *Table[H, V]) ActiveSessions() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.activeLocked()
}

// Draining reports whether the table refuses new Runs.
func (t *Table[H, V]) Draining() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.drained != nil
}

// Drain makes the table refuse new Runs, and returns a channel closed once
// every Run admitted before, and every caller that entered, is done. The first
// call starts the wait and reports first; a later one returns the same
// channel.
func (t *Table[H, V]) Drain() (done <-chan struct{}, first bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.drained != nil {
		return t.drained, false
	}
	drained := make(chan struct{})
	t.drained = drained
	go func() {
		t.mu.Lock()
		for t.inflight > 0 || t.inside > 0 {
			t.idle.Wait()
		}
		t.mu.Unlock()
		close(drained)
	}()
	return drained, true
}

// Drained returns the channel Drain made, or nil before the first Drain.
func (t *Table[H, V]) Drained() <-chan struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.drained
}
