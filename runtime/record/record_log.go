package record

import (
	"context"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// logState is what a Record's log says of itself: how long it is, and who
// writes it.
type logState struct {
	// head is the Seq of the last Entry the store holds, and last the number
	// of the last Event numbered, stored or not.
	head uint64
	last uint64
	// claim names the Record's writer as its facts last named it, and busy
	// says that writer is using the Record.
	claim Claim
	busy  bool
}

// journal is what a Record that is written has beside its state: the Events
// that wait for the next write, and whose write it will be. A Record without
// one, which was never stored or is only read, queues nothing, so it does not
// grow.
type journal struct {
	// instance names the Instance whose writes the Entries are.
	instance string
	pending  []core.Event
	// write has the Record's writer write what is pending now, and not with its
	// next step.
	write func(context.Context)
	// copied are the Entries of another Record that a clone's log starts with,
	// until its first write takes them.
	copied []Entry
}

// startLog gives a Record that was never stored its journal, with its state as
// the first Event, session_created, a Checkpoint. The Segments the Context
// starts with are stored once, each as its own Entry after it, and then the
// notices that wait are queued again, under their numbers in this log. The open
// Run of a Document is not of this log, so it is open no more; it is still
// counted. A Run of the Record's own goes on.
func (s *Record) startLog(instance string) {
	s.journal = &journal{instance: instance}
	s.window.clear()
	s.log.last = 0
	created := core.SessionCreated{Header: s.header(), CreatedAt: s.createdAt, RecordEpoch: s.epoch}
	created.Time = s.createdAt
	if s.parentID != "" {
		created.ForkedFrom = &core.ForkedFrom{SessionID: models.SessionID(s.parentID), Number: s.parentSeq}
	}
	s.number(s.checkpoint().created(created))
	for _, number := range s.segments.used {
		s.number(core.SegmentClosed{Header: s.header(), Segment: s.segments.closed[number].Clone()})
	}
	if s.importedRun != "" {
		// [CONTRACT] a Run of another log is not open in this one, or a Checkpoint or the next claim would write it as one that was.
		s.totals.forgetOpen(s.importedRun)
	}
	s.importedRun = ""
	// [CONTRACT] no Entry of this log says that these messages wait, so a later Checkpoint must not name them.
	s.queued = nil
	waiting := s.notices
	s.notices = nil
	for _, notice := range waiting {
		// [DATA-LOSS] the numbers start again here, and a notice under its old one is in no Entry and could be taken for another.
		s.commit(core.NoticeQueued{Header: s.header(), Message: notice.Message.Clone()})
	}
}

// takeEntries returns the Entries of the pending Events, numbered from
// head+1, the Events themselves, and the Header the store keeps once they are
// written, and clears them. The log a clone copied goes first (copiedLog). The
// Record's head moves only when stored confirms the write.
func takeEntries(s *Record) ([]Entry, []core.Event, Header, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.journal == nil || len(s.journal.pending) == 0 {
		return nil, nil, Header{}, nil
	}
	entries, events, err := s.copiedLog()
	if err != nil {
		return nil, nil, Header{}, err
	}
	for _, event := range s.journal.pending {
		entry, err := entryOf(event, s.journal.instance)
		if err != nil {
			return nil, nil, Header{}, err
		}
		// [DATA-LOSS] an Entry at another position than its Event's number would be read as another Event.
		if at := s.log.head + uint64(len(entries)) + 1; entry.Seq != at {
			return nil, nil, Header{}, errorf(models.CodeInternalInvariant, "Event %d queued at position %d", entry.Seq, at)
		}
		entries, events = append(entries, entry), append(events, event)
	}
	s.journal.pending, s.journal.copied = nil, nil
	return entries, events, Header{Epoch: s.epoch, Info: s.listing()}, nil
}

// copiedLog returns the Entries a clone copied, and the Event of the first of
// them, its session_created: the others happened in another Session, where they
// were published. Both are empty once the clone is written, and for any other
// Record.
func (s *Record) copiedLog() ([]Entry, []core.Event, error) {
	copied := s.journal.copied
	if len(copied) == 0 {
		return nil, nil, nil
	}
	created, err := copied[0].Event(models.SessionID(s.id))
	if err != nil {
		return nil, nil, err
	}
	return copied, []core.Event{created}, nil
}

// stored records that the store now holds every Entry up to seq.
func stored(s *Record, seq uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.log.head = max(s.log.head, seq)
	s.spilled.trim(s.log.head, defaultSpillCacheBytes)
}

// Head returns the Seq of the last Entry the store holds for this Record, or
// 0 when the Record has never been stored.
func (s *Record) Head() uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.log.head
}
