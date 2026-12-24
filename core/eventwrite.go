package core

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/jinhuang712/gotato/models"
)

// sessionEvents is the Session's Events: where they are kept, in what order
// they are sent, and how far they have been numbered. mu is the first of the
// Session's locks in order: events, then run (the span of a Run is opened and
// closed under both), then queue.
type sessionEvents struct {
	// journal keeps the Session's stored Events: the Transcript's Journal when
	// it declares one, and a numbering of its own otherwise.
	journal Journal
	// feed is where the Session's Events go. ownFeed says the Session made it
	// and so closes it.
	feed    *Feed
	ownFeed bool
	// sendStored says the Session sends the stored Events it writes to feed.
	// A Feed has one sender of stored Events, the one that holds the lock that
	// numbers them: the Session, for a Feed of its own or for Events it numbers
	// in memory, and otherwise the host's Journal, a store.Writer, which sends
	// every Event it writes, the Session's among them, under its own lock.
	// Deltas are always the Session's to send.
	sendStored bool
	// staged holds the stored Events of the step in progress, on the Session
	// goroutine. They are written, and then sent, by flush.
	staged []Event
	// mu makes a write and its sending one step, so Events reach subscribers in
	// the order of their numbers, whichever goroutine of the Session writes
	// them.
	mu sync.Mutex
	// last is the number of the last stored Event the Session wrote.
	last atomic.Uint64
}

// nowHeader returns the Header of an Event that another goroutine writes
// (a queued message, an Abort, a drop). It names no Run: writeEvents stamps the
// Run and the Turn when it numbers the Event, so an Event of a Run is always
// between that Run's run_started and run_ended.
func (s *Session) nowHeader() Header {
	return NewHeader(s.def.id, "", 0)
}

// stage queues stored Events of the step in progress. They ride the write of
// the step, in flush, and reach subscribers only after it. Only the Session
// goroutine stages.
func (s *Session) stage(events ...Event) {
	s.events.staged = append(s.events.staged, events...)
}

// flush writes the staged Events, and then sends them (see
// sessionEvents.sendStored). A failed write fails the Run: nothing that was not
// stored is sent.
func (s *Session) flush(ctx context.Context) *models.RuntimeError {
	if len(s.events.staged) == 0 {
		return nil
	}
	events := s.events.staged
	s.events.staged = nil
	return s.write(ctx, events...)
}

// flushNumbered is flush that also returns the number of the last staged Event
// of the given kind, 0 when it wrote none.
func (s *Session) flushNumbered(ctx context.Context, kind EventKind) (uint64, *models.RuntimeError) {
	if len(s.events.staged) == 0 {
		return 0, nil
	}
	events := s.events.staged
	s.events.staged = nil
	written, err := s.writeEvents(ctx, events)
	if err != nil {
		return 0, err
	}
	return numberOf(written, kind), nil
}

// numberOf is the number of the last Event of kind among written, 0 with none.
// A Journal may return Events it had queued before those it was given, such as a
// metadata change, so the Event is looked for and not taken by its place.
func numberOf(written []Event, kind EventKind) uint64 {
	for _, event := range slices.Backward(written) {
		if event.Kind() == kind {
			return event.Head().Number
		}
	}
	return 0
}

// write keeps events in the Journal and sends every Event it wrote, under one
// lock, so that Events are sent in the order of their numbers. When the host's
// Journal sends them, it has done so by the time Write returns. It is safe to
// call from any goroutine: an Event written between two steps of a Run, such as
// a queued message or an Abort, has a Header that names no Run (nowHeader).
func (s *Session) write(ctx context.Context, events ...Event) *models.RuntimeError {
	_, err := s.writeEvents(ctx, events)
	return err
}

// writeEvents is write that also returns the Events it wrote, numbered. What
// it sends is without the body of a spilled result.
//
// Under events.mu it keeps the span of the Run: it opens when run_started is
// written and closes when run_ended is. An Event with no RunID is stamped with
// the open Run and its Turn as it is numbered, or left without a Run when none
// is open, so that no Event of a Run falls outside its run_started and
// run_ended, whichever goroutine wrote it.
func (s *Session) writeEvents(ctx context.Context, events []Event) ([]Event, *models.RuntimeError) {
	s.events.mu.Lock()
	defer s.events.mu.Unlock()
	events, span := s.openSpan(events)
	written, err := s.writeJournal(ctx, events)
	s.closeSpan(events, span, err)
	if stopped := stoppedBy(ctx, "Journal", err); stopped != nil {
		return nil, stopped
	}
	if err != nil {
		return nil, journalError(err)
	}
	for _, event := range written {
		if number := event.Head().Number; number > s.events.last.Load() {
			s.events.last.Store(number)
		}
		if s.events.sendStored {
			s.events.feed.publish(withoutBody(event))
		}
	}
	return written, nil
}

// span is the Run whose Events a write numbers, nil with none in flight, and
// the Turn that was open in it before the write.
type span struct {
	run  *run
	turn models.TurnNumber
}

// openSpan places events in the span of the Run in flight, in write order (see
// place). It returns the Events to write and the span they fall in.
// [CONCURRENCY] caller holds events.mu; the span opens and abortBeforeStart is read in one run.mu step, so an Abort either sees the span open or is written here.
func (s *Session) openSpan(events []Event) ([]Event, span) {
	s.run.mu.Lock()
	defer s.run.mu.Unlock()
	r := s.run.current
	if r == nil {
		return events, span{}
	}
	before := span{run: r, turn: r.openTurn}
	out := make([]Event, 0, len(events)+1)
	for _, event := range events {
		out = append(out, r.place(event)...)
	}
	return out, before
}

// place returns what is written for event. A run_started opens the span of the
// Run, with an Abort that came before it right behind it; the start and the end
// of a Turn move the open Turn; and any other Event that names no Run is
// stamped with the Run and its open Turn.
// [CONCURRENCY] caller holds run.mu.
func (r *run) place(event Event) []Event {
	switch event.Kind() {
	case EventKindRunStarted:
		r.open, r.openTurn = true, 0
		if r.abortBeforeStart {
			r.abortBeforeStart = false
			return []Event{event, AbortRequested{Header: NewHeader(r.s.def.id, r.id, 0)}}
		}
	case EventKindTurnStarted:
		r.openTurn = event.Head().Turn
	case EventKindTurnEnded:
		if r.openTurn == 0 {
			// [CONTRACT] a turn_ended follows its turn_started, which a Journal may have refused before it takes this write.
			return nil
		}
		r.openTurn = 0
	default:
		if event.Head().RunID == "" && r.open {
			event = withHeader(event, func(h *Header) { h.RunID, h.Turn = r.id, r.openTurn })
		}
	}
	return []Event{event}
}

// closeSpan closes the Run's span after a successful write of run_ended or
// restores the open Turn after a failed write.
// [CONCURRENCY] caller holds events.mu: nothing is numbered inside the Run after its run_ended.
func (s *Session) closeSpan(events []Event, before span, writeErr error) {
	r := before.run
	if r == nil {
		return
	}
	s.run.mu.Lock()
	defer s.run.mu.Unlock()
	if writeErr != nil {
		// [DATA-LOSS] a failed write leaves the previous Turn open in the journal.
		r.openTurn = before.turn
		return
	}
	if slices.ContainsFunc(events, func(e Event) bool { return e.Kind() == EventKindRunEnded }) {
		r.open, r.openTurn = false, 0
	}
}

// send sends a delta at once. It is marked with the number of the stored Event
// it follows, and never stored.
func (s *Session) send(event Event) {
	s.events.feed.publish(event)
}

// reportExtension stores an ExtensionFailed Event for an advisory extension
// that failed during a Run, on the Session goroutine. An inspection of the
// Context runs the same extensions with no Run in flight, and stores nothing.
func (s *Session) reportExtension(stage string, failure *models.RuntimeError) {
	s.run.mu.Lock()
	r := s.run.current
	s.run.mu.Unlock()
	if r != nil {
		s.stage(ExtensionFailed{Header: r.header(), Stage: stage, Code: failure.Code})
	}
}

// writeJournal writes events to the Journal; a panic in it is an error.
func (s *Session) writeJournal(ctx context.Context, events []Event) (written []Event, err error) {
	defer recoverPanic("Journal", &err)
	return s.events.journal.Write(ctx, events)
}
