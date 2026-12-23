package record

import (
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// The names below left the public API; the external tests reach them here.

var (
	LayerOf = layerOf
)

// FromEntries rebuilds a Record from its log, as the writer that goes on with it.
func FromEntries(entries []Entry) (*Record, error) {
	rec, err := view(entries)
	if err == nil {
		rec.journal = &journal{}
	}
	return rec, err
}

// CloseWithoutCheckpoint closes a Segment that no Checkpoint lists.
func (s *Record) CloseWithoutCheckpoint(segment core.Segment) (core.Segment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	number, err := s.segments.numberFor(segment.Number)
	if err != nil {
		return core.Segment{}, err
	}
	segment.Number = number
	return s.writeSegment(segment), nil
}

// CheckpointSegments makes the Context the closed Segments of numbers and tail.
func (s *Record) CheckpointSegments(why core.CompactionWhy, numbers []int, tail []models.Message, compaction *core.Compaction) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.segments.check(numbers, core.Segment{Number: -1}); err != nil {
		return err
	}
	s.compact(why, newContext{numbers: numbers, tail: tail}, compaction)
	return nil
}

// StartLog gives r its journal, as storing r does.
func StartLog(r *Record) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.startLog("")
}

// TakePending returns r's pending Entries and marks them stored.
func TakePending(r *Record) []Entry {
	entries, _, _, err := takeEntries(r)
	if err != nil {
		panic(err)
	}
	if len(entries) > 0 {
		stored(r, entries[len(entries)-1].Seq)
	}
	return entries
}

// ChangeContextInPlace changes the first Part of the first Message of r's
// Context in place, and returns what the first Message of Segment number reads
// after that. ok is false when r holds no such Message or Segment.
func ChangeContextInPlace(r *Record, number int) (segmentText string, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.messages) == 0 || len(r.segments.closed[number].Messages) == 0 {
		return "", false
	}
	r.messages[0].Parts[0].Text = "changed in place"
	return models.TextOf(r.segments.closed[number].Messages[0]), true
}

// DefaultEventLimit is the number of Events a Record keeps in memory.
const DefaultEventLimit = eventLimit

// WithEventLimit bounds the Events kept in memory. Zero keeps
// DefaultEventLimit; a negative value keeps none.
func WithEventLimit(limit int) Option {
	return func(s *Record) {
		if limit == 0 {
			limit = eventLimit
		}
		s.window.limit = limit
	}
}

// WithRecordClock overrides the Record's clock.
func WithRecordClock(now func() time.Time) Option {
	return func(s *Record) { s.now = now }
}

// Checkpoint makes the Context messages alone, with no Segments.
func (s *Record) Checkpoint(why core.CompactionWhy, messages []models.Message, compaction *core.Compaction) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.compact(why, newContext{tail: messages}, compaction)
}

// NotRunToolResult is notRunToolResult.
const NotRunToolResult = notRunToolResult
