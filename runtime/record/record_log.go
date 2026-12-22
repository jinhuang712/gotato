package record

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// logState is where a Record stands with its log: what the store holds of it,
// what waits for the next write, and whose writes they are. The Record's lock
// guards it.
type logState struct {
	// head is the Seq of the last Entry the store holds, and last the number
	// of the last Event numbered, stored or not. The log turns on once the
	// Record is stored; from then on every change queues its Event in
	// pending, until a write takes it.
	head    uint64
	last    uint64
	on      bool
	pending []core.Event
	// copied are the Entries of another Record that a clone's log starts with,
	// until its first write takes them.
	copied []Entry
	// instance names the Instance whose writes this Record's Entries are,
	// and claim the Record's writer as its facts last named it. busy says that
	// writer is using the Record.
	instance string
	claim    Claim
	busy     bool
}

// startLog turns the Record's log on, with the Record's current state as its
// first Event, session_created, a Checkpoint. A Record keeps no pending
// Events until then, so one that is never stored does not grow.
func (s *Record) startLog() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.log.on = true
	s.log.pending = nil
	s.window.clear()
	s.log.last = 0
	if s.epoch == "" {
		s.epoch = newEpoch()
	}
	// The Segments the Context starts with are stored once, each as its own
	// Entry after this Checkpoint, so session_created holds the tail alone.
	tail := cloneMessages(s.messages[min(s.segments.prefixLen(), len(s.messages)):])
	created := core.SessionCreated{
		Header:      s.header(),
		CreatedAt:   s.createdAt,
		RecordEpoch: s.epoch,
		Messages:    tail,
		Metadata:    maps.Clone(s.metadata),
		Compactions: slices.Clone(s.compactions),
		Segments:    slices.Clone(s.segments.used),
		Tail:        tailPositions(tail, s.segments.positions),
		Runs:        s.totals.count(),
		Usage:       s.totals.usage,
		LastRunEnd:  s.totals.lastRunEnd,
	}
	created.Time = s.createdAt
	if s.parentID != "" {
		created.ForkedFrom = &core.ForkedFrom{SessionID: models.SessionID(s.parentID), Number: s.parentSeq}
	}
	s.number(created)
	for _, number := range s.segments.used {
		s.number(core.SegmentClosed{Header: s.header(), Segment: s.segments.closed[number].Clone()})
	}
}

// takePending returns the Entries of the pending Events, numbered from
// head+1, the Events themselves, and the Header the store keeps once they are
// written, and clears them. The log a clone copied goes first (copiedLog). The
// Record's head moves only when stored confirms the write.
func (s *Record) takePending() ([]Entry, []core.Event, Header, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.log.pending) == 0 {
		return nil, nil, Header{}, nil
	}
	entries, events, err := s.copiedLog()
	if err != nil {
		return nil, nil, Header{}, err
	}
	entries = slices.Grow(entries, len(s.log.pending))
	for _, event := range s.log.pending {
		entry, err := entryOf(event, s.log.instance)
		if err != nil {
			return nil, nil, Header{}, err
		}
		if at := s.log.head + uint64(len(entries)) + 1; entry.Seq != at {
			return nil, nil, Header{}, models.ErrorOf(models.CodeInternalInvariant, fmt.Sprintf("record: Event %d queued at position %d", entry.Seq, at))
		}
		entries = append(entries, entry)
	}
	events = append(events, s.log.pending...)
	s.log.pending, s.log.copied = nil, nil
	return entries, events, Header{Epoch: s.epoch, Info: s.infoLocked()}, nil
}

// stored records that the store now holds every Entry up to seq.
func (s *Record) stored(seq uint64) {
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

// checkpoint replaces the committed Messages with messages, as a Compaction
// does, records compaction when it is not nil, and appends a compaction_ended
// Event, a Checkpoint, to the log. The Context is then messages alone, with no
// Segments (a compaction that closes a Segment writes a Checkpoint that lists
// it instead).
// Nothing written before is rewritten: the Messages it replaces stay in the
// store, and a load starts after them. It must not run while a Run is using
// the Record.
func (s *Record) checkpoint(why core.CompactionWhy, messages []models.Message, compaction *core.Compaction) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = cloneMessages(messages)
	s.segments.used = nil
	s.checkpointLocked(why, messages, compaction)
}

// fromEntries rebuilds a Record from its log, starting at a Checkpoint: the
// facts a Store loads, or the whole log. The Entries must be in Seq order. The
// facts alone rebuild the whole Record, and log Entries, when present, add
// only Events to its window. An Entry of an unknown kind is refused rather
// than misread.
func fromEntries(entries []Entry) (*Record, error) {
	return rebuildRecord(entries, true, nil)
}

// rebuildRecord rebuilds a Record from entries, which start at a Checkpoint.
// segments are the segment_closed Entries from before that Checkpoint, which
// it may list.
func rebuildRecord(entries []Entry, retain bool, segments []Entry) (*Record, error) {
	if len(entries) == 0 || !entries[0].IsCheckpoint() {
		return nil, models.ErrorOf(models.CodeInvalidArgument, "record: a log must start at a checkpoint")
	}
	s := &Record{
		now: time.Now, metadata: map[string]string{}, segments: newSegmentBook(),
		window: eventWindow{limit: defaultEventLimit}, replay: replayState{retainRead: retain, lastToolIdx: -1},
	}
	if err := applySegments(s, segments); err != nil {
		return nil, err
	}
	if err := applyLog(s, entries); err != nil {
		return nil, err
	}
	if s.id == "" {
		return nil, models.ErrorOf(models.CodeInvalidArgument, "record: checkpoint has no id")
	}
	prefixLen, err := s.resolveSegments()
	if err != nil {
		return nil, err
	}
	before := len(s.messages)
	s.closeParts("")
	s.replay.cutOff = slices.Clone(s.messages[before:])
	s.messages = repair(s.messages, s.replay.started, prefixLen)
	s.replay.started = nil
	s.log.head = entries[len(entries)-1].Seq
	s.log.last = s.log.head
	s.log.on = true
	return s, nil
}
