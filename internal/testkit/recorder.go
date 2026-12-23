package testkit

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/core"
)

// EventRecorder keeps every Event of a Subscription in order, for a test to
// read. It reads the Subscription on a goroutine of its own, as any
// subscriber does, so the Session under test never waits for it.
type EventRecorder struct {
	sub core.Subscription
	// published is how many Events the Session has published since the
	// recording began. It is nil for a Subscription, which has no such count.
	published func() uint64

	mu sync.Mutex
	// changed is signaled when any field below changes.
	changed *sync.Cond
	events  []core.Event
	// read is how many Events the recorder has read, those a Reset dropped
	// among them.
	read uint64
	// ended says that the Subscription has no more Events.
	ended bool
}

const (
	// recorderBuffer is the buffer of RecordEvents' Subscription: large enough
	// that a test never overflows it.
	recorderBuffer = 1 << 16
	// settleLimit is how long the recorder may take to catch up with the
	// Session. Only a hang reaches it.
	settleLimit = 30 * time.Second
)

// RecordEvents subscribes to a live Session and records every Event it
// publishes from now on, the stored Events and the deltas. Call it right after
// NewSession, before the first Prompt. Events waits until the recorder has
// read everything the Session has published, so a test can read the
// recording as soon as Prompt returns.
func RecordEvents(s *core.Session) *EventRecorder {
	sub, err := s.Subscribe(context.Background(), core.SubscribeBuffer(recorderBuffer))
	if err != nil {
		panic("testkit: " + err.Error())
	}
	base := published(s)
	return newRecorder(sub, func() uint64 { return published(s) - base })
}

// RecordSubscription records every Event of sub until it ends. Events returns
// what has arrived so far; Wait waits for more.
func RecordSubscription(sub core.Subscription) *EventRecorder { return newRecorder(sub, nil) }

func newRecorder(sub core.Subscription, published func() uint64) *EventRecorder {
	r := &EventRecorder{sub: sub, published: published}
	r.changed = sync.NewCond(&r.mu)
	go r.record()
	return r
}

// record reads the Subscription until it ends.
func (r *EventRecorder) record() {
	for {
		event, err := r.sub.Next(context.Background())
		r.mu.Lock()
		if err != nil {
			r.ended = true
		} else {
			r.events = append(r.events, event)
			r.read++
		}
		r.changed.Broadcast()
		r.mu.Unlock()
		if err != nil {
			return
		}
	}
}

// Events returns the recorded Events, in the order they were published.
func (r *EventRecorder) Events() []core.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.settle()
	return slices.Clone(r.events)
}

// Wait blocks until the recording holds an Event for which match is true, the
// Subscription has ended or timeout passes, and reports whether it found one.
func (r *EventRecorder) Wait(timeout time.Duration, match func(core.Event) bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.await(timeout, func() bool { return slices.ContainsFunc(r.events, match) })
}

// Close ends the Subscription and the recorder's goroutine.
func (r *EventRecorder) Close() {
	_ = r.sub.Close()
	r.mu.Lock()
	defer r.mu.Unlock()
	for !r.ended {
		r.changed.Wait()
	}
}

// Reset drops the Events published so far.
func (r *EventRecorder) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.settle()
	r.events = nil
}

// settle waits until the recorder has read all that the Session has
// published, and panics when it cannot, since a short recording would fail the
// test far from the cause. The caller holds mu.
func (r *EventRecorder) settle() {
	if r.published == nil {
		return
	}
	settled := func() bool { return r.ended || r.read >= r.published() }
	if !r.await(settleLimit, settled) {
		panic(fmt.Sprintf("testkit: the recorder read %d of %d Events in %s", r.read, r.published(), settleLimit))
	}
}

// await waits until reached is true, the Subscription has ended or limit
// passes, and returns what reached says then. The caller holds mu.
func (r *EventRecorder) await(limit time.Duration, reached func() bool) bool {
	expired := false
	timer := time.AfterFunc(limit, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		expired = true
		r.changed.Broadcast()
	})
	defer timer.Stop()
	for !reached() {
		if r.ended || expired {
			return false
		}
		r.changed.Wait()
	}
	return true
}

// Kinds returns the recorded Event kinds in order.
func (r *EventRecorder) Kinds() []core.EventKind { return KindsOf(r.Events()) }

// KindsOf returns the kinds of events, in order.
func KindsOf(events []core.Event) []core.EventKind {
	out := make([]core.EventKind, len(events))
	for i, event := range events {
		out[i] = event.Kind()
	}
	return out
}

// OfKind returns the recorded Events of one kind.
func (r *EventRecorder) OfKind(kind core.EventKind) []core.Event {
	var out []core.Event
	for _, event := range r.Events() {
		if event.Kind() == kind {
			out = append(out, event)
		}
	}
	return out
}
