package record

import (
	"context"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// eventLimit bounds the Events a Record keeps in memory. Older Events
// are dropped first; Runs, Messages, and Usage are never dropped, and the
// store keeps every Event.
const eventLimit = 1000

// eventWindow is the window of stored Events a Record keeps in memory, in a
// ring once it is full.
type eventWindow struct {
	events []core.Event
	// head is the position of the oldest Event in events.
	head int
	// limit is the most Events the window keeps; a negative one keeps none.
	limit int
}

// retain keeps one Event in the bounded window.
func (w *eventWindow) retain(event core.Event) {
	switch {
	case w.limit < 0:
	case len(w.events) < w.limit:
		w.events = append(w.events, event)
	default:
		w.events[w.head] = event
		w.head = (w.head + 1) % w.limit
	}
}

// retained returns the retained Events in insertion order. When the ring
// buffer has wrapped it returns a fresh slice; otherwise it aliases w.events
// and must only be read under the lock.
func (w *eventWindow) retained() []core.Event {
	if w.head == 0 {
		return w.events
	}
	out := make([]core.Event, 0, len(w.events))
	out = append(out, w.events[w.head:]...)
	out = append(out, w.events[:w.head]...)
	return out
}

// clear forgets the Events of the window.
func (w *eventWindow) clear() {
	w.events, w.head = nil, 0
}

// Events returns the stored Events the Record keeps in memory, in order: the
// last 1,000 of them. Events are values; do not modify what they point to.
func (s *Record) Events() []core.Event {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.window.retained())
}

// number gives event the next number, keeps it in the window, and queues it
// for the next write of a Record that is written.
func (s *Record) number(event core.Event) core.Event {
	s.log.last++
	event = withNumber(event, s.log.last)
	s.window.retain(withoutBody(event))
	if s.journal != nil {
		s.journal.pending = append(s.journal.pending, event)
	}
	s.touch()
	return event
}

// queue notes a change of the Record's own, such as one of its metadata, and
// queues its Event for the next write. A Record that is not written has
// changed all the same, and queues nothing.
func (s *Record) queue(event core.Event) {
	s.touch()
	if s.journal != nil {
		s.number(event)
	}
}

// Emit has the Record's Writer write a stored Event at once, such as a
// CompactionStarted, so that whoever follows the Session learns of a long step
// while it lasts. The Store is given the values of ctx, such as who asks, and a
// ctx that is canceled still writes. A write that fails stops the Writer, whose
// next write returns the error. Emit does nothing while the Record is not stored.
func (s *Record) Emit(ctx context.Context, event core.Event) {
	if write := s.enqueue(event); write != nil {
		write(ctx)
	}
}

// enqueue queues event, and returns how the Record's writer writes it: a write
// takes the Record's lock itself.
func (s *Record) enqueue(event core.Event) (write func(context.Context)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.journal == nil {
		return nil
	}
	s.number(withSession(event, models.SessionID(s.id)))
	return s.journal.write
}

// EventsAfter implements core.EventSource from the Events the Record keeps
// in memory. It fails with core.ErrEventsLost when the window no longer
// reaches back to after, as a Record that is not stored cannot read them again;
// a stored Record's Writer is the source of its Session.
func (s *Record) EventsAfter(_ context.Context, after uint64, _ int) ([]core.Event, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	window := s.window.retained()
	if (len(window) == 0 && s.log.last > after) || (len(window) > 0 && window[0].Head().Number > after+1) {
		return nil, core.ErrEventsLost
	}
	var out []core.Event
	for _, event := range window {
		if event.Head().Number > after {
			out = append(out, event)
		}
	}
	return out, nil
}

// Write implements core.Journal: it skips unchanged metadata, numbers the
// remaining Events, folds them into the Record's state, and keeps them. The
// Events of a stored Record also wait for the next write of its Writer, which
// numbers them the same way.
func (s *Record) Write(_ context.Context, events []core.Event) ([]core.Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]core.Event, 0, len(events))
	for _, event := range events {
		if changed, ok := event.(core.MetadataChanged); ok && s.holds(changed.Key, changed.Value) {
			continue
		}
		out = append(out, s.commit(withSession(event, models.SessionID(s.id))))
	}
	return out, nil
}

// commit numbers event and folds it into the state. A Message it commits is in
// the Context already.
func (s *Record) commit(event core.Event) core.Event {
	written := s.number(event)
	s.keepSpilled(written)
	s.fold(written)
	s.segments.indexMessage(written, written.Head().Time)
	return written
}
