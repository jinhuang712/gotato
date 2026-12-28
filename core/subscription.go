package core

import (
	"context"
	"errors"
	"io"
	"slices"
	"sync"

	"github.com/jinhuang712/gotato/models"
)

// Subscription is a queue of Events, in order: a Run's, a Session's from any
// number, or an Instance's. The Session that fills it never waits for it: a
// subscriber that reads slowly slows only itself.
type Subscription interface {
	// Next returns the next Event. It returns io.EOF once the stream has
	// ended, and ctx's error when ctx ends first. A stream that ends because
	// the context given to Subscribe ended returns that context's error (also
	// context.Canceled), never io.EOF: io.EOF is a clean end only.
	Next(ctx context.Context) (Event, error)
	// Close ends the subscription at once, and drops what is queued.
	Close() error
	// End ends the stream after the Events already queued for it: Next
	// returns them, and then io.EOF.
	End()
}

// subscription is one subscriber: a bounded queue the Feed fills, and one
// goroutine that forwards it in order.
type subscription struct {
	subscribeConfig

	feed *Feed

	filterMu sync.Mutex // serializes calls of filter

	mu    sync.Mutex
	queue []Event
	// late are the Events that came while the subscriber was behind and that
	// nothing can read again: they follow what the catch-up reads.
	late   []Event
	cursor uint64 // number of the last stored Event queued or delivered
	// cursorSet is false for a live subscriber until the first stored Event
	// reaches it, which is where its stream starts.
	cursorSet bool
	behind    bool // an Event was missed: catch up from the source after cursor
	skipped   uint64
	ending    bool
	err       error

	wake chan struct{}
	out  chan Event
	done chan struct{}
	once sync.Once
}

func (s *subscription) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// passes runs the subscriber's filter. The publisher's goroutine (offer) and
// the subscriber's own (catch-up and tail reads) both call it, so the calls are
// serialized: the filter is never run by two goroutines at once. No lock of
// the Feed or the subscription is held. A panic is the error.
func (s *subscription) passes(event Event) (keep bool, err error) {
	if s.filter == nil {
		return true, nil
	}
	// [LIVENESS] a panic in a filter ends this one Subscription; it would end the process, or leave the Feed's lock held.
	keep, err = hostValue("SubscribeFilter", func() bool {
		s.filterMu.Lock()
		defer s.filterMu.Unlock()
		return s.filter(event)
	})
	return keep, callbackFailure(err)
}

// callbackFailure returns a panic of host code as a RuntimeError that Next
// returns. An error the host returned, and nil, stay as they are.
func callbackFailure(err error) error {
	panicked, ok := errors.AsType[*panicError](err)
	if !ok {
		return err
	}
	return runtimeError(models.CodeExtensionFailure, "Subscription", panicked.Public(), err)
}

// offer puts an Event in the queue without ever blocking. No lock of the Feed
// is held: the filter runs first, with no lock at all. A filter that panics
// ends this subscription.
func (s *subscription) offer(event Event, label string) {
	// Deltas have no stored position, so skipping one never moves the cursor.
	if s.noDeltas && event.Class() == EventClassDelta {
		return
	}
	select {
	case <-s.done:
		return
	default:
	}
	keep, err := s.keeps(event, label)
	if err != nil {
		s.finish(err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.ending:
	case keep:
		s.enqueue(event)
	default:
		s.pass(event)
	}
}

// enqueue queues an Event the subscriber asked for. A stored one that follows a
// gap or finds no room is left to the source, and one nothing repeats waits
// until the subscriber has caught up. The caller holds s.mu.
func (s *subscription) enqueue(event Event) {
	loss := s.feed.lossOf(event)
	if s.behind {
		if loss == mustKeep {
			s.late = append(s.late, event)
		}
		return
	}
	stored := loss == readAgain
	if stored && !s.inSequence(event.Head().Number) {
		return
	}
	if s.push(event, loss) && stored {
		s.moveTo(event)
	}
}

// pass moves the cursor past a stored Event the subscriber did not ask for. The
// caller holds s.mu.
func (s *subscription) pass(event Event) {
	if !s.behind && s.feed.lossOf(event) == readAgain && s.inSequence(event.Head().Number) {
		s.moveTo(event)
	}
}

// moveTo makes event the last stored one the subscriber has been given. The
// caller holds s.mu.
func (s *subscription) moveTo(event Event) {
	s.cursor, s.cursorSet = event.Head().Number, true
}

// loss is what becomes of an Event that a subscriber has no room for.
type loss int

const (
	// droppable: it is lost, and an Instance's Feed says how many were.
	droppable loss = iota
	// readAgain: the subscriber reads it from the source, by its number.
	readAgain
	// mustKeep: it has no number and nothing repeats it, so it is queued past
	// the bound. A Session's Feed has one such Event, its session_unloaded.
	mustKeep
)

// lossOf is the loss of event on this Feed.
func (f *Feed) lossOf(event Event) loss {
	switch {
	case f.mixed, event.Class() == EventClassDelta:
		return droppable
	case event.Class() == EventClassStored:
		return readAgain
	}
	return mustKeep
}

// push queues an Event, making room when the queue is full, and reports whether
// it did. The caller holds s.mu.
func (s *subscription) push(event Event, loss loss) bool {
	if loss != mustKeep && len(s.queue) >= s.buffer && !s.makeRoom(loss) {
		return false
	}
	s.queue = append(s.queue, event)
	s.signal()
	return true
}

// keeps runs the subscriber's filter and then its label filter. A panic in
// either is the error.
func (s *subscription) keeps(event Event, label string) (bool, error) {
	keep, err := s.passes(event)
	if err == nil && keep && s.labeled != nil {
		keep, err = hostValue("SubscribeLabelFilter", func() bool { return s.labeled(event, label) })
		err = callbackFailure(err)
	}
	return keep, err
}

// inSequence reports whether the stored Event numbered number comes right
// after the cursor, or starts the stream. A gap sets the subscription behind.
// The caller holds s.mu.
func (s *subscription) inSequence(number uint64) bool {
	if !s.cursorSet {
		return true
	}
	if number <= s.cursor {
		return false
	}
	if number > s.cursor+1 {
		// An Event was written that this Feed was not given: another Instance
		// wrote it. Read it, and what follows, from the Record.
		s.fallBehind()
		return false
	}
	return true
}

// fallBehind makes the subscriber read what follows the cursor from the source.
// The caller holds s.mu.
func (s *subscription) fallBehind() {
	s.behind = true
	s.signal()
}

// makeRoom frees a place in a full queue by dropping the oldest delta, and
// reports whether it did. With none to drop, the Event that has no room is
// itself lost, as loss says. The caller holds s.mu.
func (s *subscription) makeRoom(loss loss) bool {
	dropped := s.dropOldestDelta()
	switch {
	case s.feed.mixed:
		s.skipped++ // the delta that went, or the Event that found no room
	case !dropped && loss == readAgain:
		s.fallBehind()
	}
	return dropped
}

// dropOldestDelta removes the oldest delta from the queue, and reports
// whether there was one. The caller holds s.mu.
func (s *subscription) dropOldestDelta() bool {
	i := slices.IndexFunc(s.queue, func(e Event) bool { return e.Class() == EventClassDelta })
	if i < 0 {
		return false
	}
	s.queue = slices.Delete(s.queue, i, i+1)
	return true
}

// End implements Subscription. The stream delivers what is queued, catches up if
// it must, and then returns io.EOF.
func (s *subscription) End() {
	s.mu.Lock()
	s.ending = true
	s.mu.Unlock()
	s.signal()
}

func (s *subscription) finish(err error) {
	s.once.Do(func() {
		s.mu.Lock()
		s.err = err
		s.mu.Unlock()
		close(s.done)
		s.feed.remove(s)
	})
}

// forward is the subscriber's goroutine: it sends Events to Next in order.
func (s *subscription) forward(ctx context.Context) {
	defer close(s.out)
	w := forwarder{subscription: s}
	for {
		event, ok, err := w.take(ctx)
		if err != nil {
			s.finish(err)
			return
		}
		if !ok {
			s.finish(nil)
			return
		}
		if !w.send(ctx, event) || w.stopAt(event) {
			return
		}
	}
}

// queueState is what take learns, under the lock, when nothing is queued.
type queueState struct {
	behind bool   // the stream must be read again from the source
	cursor uint64 // the number to read after when it is behind
	ending bool   // the stream ends once the queue is empty
}

// popQueued returns the next Event the queue holds: a count of skipped Events
// first, then the oldest queued one. When it holds none, ok is false and state
// says what the subscriber does next.
func (s *subscription) popQueued() (event Event, ok bool, state queueState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.skipped > 0 {
		skipped := s.skipped
		s.skipped = 0
		return EventsSkipped{Header: NewHeader("", "", 0), Skipped: skipped}, true, queueState{}
	}
	if len(s.queue) > 0 {
		event := s.queue[0]
		s.queue = s.queue[1:]
		return event, true, queueState{}
	}
	return nil, false, queueState{behind: s.behind, cursor: s.cursor, ending: s.ending}
}

// Next implements Subscription.
func (s *subscription) Next(ctx context.Context) (Event, error) {
	select {
	case event, ok := <-s.out:
		if ok {
			return event, nil
		}
		s.mu.Lock()
		err := s.err
		s.mu.Unlock()
		if err != nil {
			return nil, err
		}
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Close implements Subscription.
func (s *subscription) Close() error {
	s.finish(nil)
	return nil
}
