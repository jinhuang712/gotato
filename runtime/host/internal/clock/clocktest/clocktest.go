// Package clocktest holds a clock that a test moves by hand, for the tests of
// the packages that take a clock.Clock.
package clocktest

import (
	"sync"
	"time"

	"github.com/jinhuang712/gotato/runtime/host/internal/clock"
)

// Manual is a Clock a test advances itself; its timers fire inside Advance, on
// the goroutine that calls it.
type Manual struct {
	mu     sync.Mutex
	now    time.Time
	timers []*timer
}

// timer is one timer of a Manual clock.
type timer struct {
	c       *Manual
	at      time.Time
	f       func()
	stopped bool
	fired   bool
}

// New returns a Manual clock that stands at now.
func New(now time.Time) *Manual { return &Manual{now: now} }

// Now returns the time the clock stands at.
func (m *Manual) Now() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.now
}

// AfterFunc arms a timer that calls f once the clock has advanced by d.
func (m *Manual) AfterFunc(d time.Duration, f func()) clock.Timer {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := &timer{c: m, at: m.now.Add(d), f: f}
	m.timers = append(m.timers, t)
	return t
}

// Timers returns how many timers were armed so far, fired and stopped ones
// too, so a test can wait until the code it runs has armed one.
func (m *Manual) Timers() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.timers)
}

// Stop keeps the timer from firing, and reports whether it was still armed.
func (t *timer) Stop() bool {
	t.c.mu.Lock()
	defer t.c.mu.Unlock()
	was := !t.stopped && !t.fired
	t.stopped = true
	return was
}

// Advance moves the clock by d and fires, in the order of their times, the
// timers that are due, each with the clock standing at its time.
func (m *Manual) Advance(d time.Duration) {
	m.mu.Lock()
	target := m.now.Add(d)
	m.mu.Unlock()
	for {
		m.mu.Lock()
		next := m.due(target)
		if next == nil {
			m.now = target
			m.mu.Unlock()
			return
		}
		next.fired = true
		if next.at.After(m.now) {
			m.now = next.at
		}
		m.mu.Unlock()
		next.f()
	}
}

// SetBack sets the clock back by d, as a machine's clock is set. Its timers
// still fire after as long as they were armed for, as a machine's do. A d below
// zero sets it on, as a machine that slept finds it.
func (m *Manual) SetBack(d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.now = m.now.Add(-d)
	for _, t := range m.timers {
		t.at = t.at.Add(-d)
	}
}

// due returns the earliest armed timer that is due by target, or nil. The
// caller holds mu.
func (m *Manual) due(target time.Time) *timer {
	var next *timer
	for _, t := range m.timers {
		if !t.stopped && !t.fired && !t.at.After(target) && (next == nil || t.at.Before(next.at)) {
			next = t
		}
	}
	return next
}
