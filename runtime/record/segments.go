package record

import (
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// firstEntry is the number of the first Entry of a log, a session_created,
// which holds the Messages its Record started with.
const firstEntry = 1

// segmentBook is the Segments a Record has seen closed, which of them the
// Context starts with, and where the Messages after them were committed.
type segmentBook struct {
	// closed holds every Segment the Record has seen closed, by number, and
	// used the numbers of those the Context starts with, in order: the
	// first Messages of the Record are their rendered Messages. max is the
	// highest number seen.
	closed map[int]core.Segment
	used   []int
	max    int
	// positions says where each Message since the last Checkpoint was
	// committed.
	positions map[models.MessageID]core.MessagePosition
}

func newSegmentBook() segmentBook {
	return segmentBook{closed: map[int]core.Segment{}, positions: map[models.MessageID]core.MessagePosition{}}
}

// add notes a Segment as closed.
func (b *segmentBook) add(segment core.Segment) {
	b.closed[segment.Number] = segment
	b.max = max(b.max, segment.Number)
}

// prefixLen is how many of the Context's Messages the used Segments render.
func (b *segmentBook) prefixLen() int {
	n := 0
	for _, number := range b.used {
		n += len(b.closed[number].Messages)
	}
	return n
}

// rendered copies the Messages that render the used Segments.
func (b *segmentBook) rendered() []models.Message {
	var out []models.Message
	for _, number := range b.used {
		out = append(out, cloneMessages(b.closed[number].Messages)...)
	}
	return out
}

// list copies the used Segments, in order.
func (b *segmentBook) list() []core.Segment {
	if len(b.used) == 0 {
		return nil
	}
	out := make([]core.Segment, len(b.used))
	for i, number := range b.used {
		out[i] = b.closed[number].Clone()
	}
	return out
}

// keepPositions narrows the positions to kept.
func (b *segmentBook) keepPositions(kept []core.MessagePosition) {
	b.positions = map[models.MessageID]core.MessagePosition{}
	for _, position := range kept {
		if position.Number == 0 {
			// A fork once stored what it inherited without a number.
			position.Number = firstEntry
		}
		b.positions[position.ID] = position
	}
}

// startTail makes the tail what a new Record starts with, whichever way it was
// made: each Message has an ID, a new one when it came with none, and its place
// in the first Entry. A Segment finds what it closed by both.
func (s *state) startTail() {
	for i := s.segments.prefixLen(); i < len(s.messages); i++ {
		s.messages[i] = withID(s.messages[i])
		id := s.messages[i].ID
		position := s.segments.positions[id]
		position.ID, position.Number = id, firstEntry
		s.segments.positions[id] = position
	}
}

// indexMessage notes where a Message was committed when event carries one.
func (b *segmentBook) indexMessage(event core.Event, at time.Time) {
	message, ok := messageOf(event)
	if !ok || message.ID == "" {
		return
	}
	b.positions[message.ID] = core.MessagePosition{ID: message.ID, Number: event.Head().Number, Time: at}
}

// Segments returns the Segments the Context starts with, in order, with the
// Messages that render them. They are the Segments the last Checkpoint uses;
// a Segment that was closed and left out of it (merged into a later one) is
// still in the log and is not listed.
func (s *Record) Segments() []core.Segment {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.segments.list()
}

// NextSegment returns the number the next Segment closed in this Record gets.
func (s *Record) NextSegment() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.segments.max + 1
}

// Tail returns the Messages after the Segments' own: what the Session has
// committed since the last Checkpoint, and the Messages that Checkpoint kept.
// A Record with no Segments returns all its Messages.
func (s *Record) Tail() []models.Message {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tail()
}

// Position says where the Record committed a Message since its last
// Checkpoint: the Entry's number and the time. ok is false for a Message the
// Record has no position for, such as one that came before the Checkpoint and
// was not kept, or one that is not stored yet.
func (s *Record) Position(id models.MessageID) (position core.MessagePosition, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	position, ok = s.segments.positions[id]
	return position, ok
}

// CloseSegment records a Segment a compaction closed and, in the same step,
// appends the Checkpoint whose Context is every Segment the Context holds now,
// in order, then the new one, then tail. It lists the Segments itself, so none
// can be dropped or moved by the caller. Both Events are queued under one lock,
// so no write holds the Segment without the Checkpoint that lists it.
//
// The Segment is written once, in a segment_closed Event with the Messages that
// render it, and the Checkpoint names it by its number. Its Messages are never
// rewritten: the provider's prompt cache reads their bytes. Its Number is
// NextSegment when it is 0.
//
// When compaction is not nil, it is recorded in the Checkpoint. When it returns
// an error, nothing was closed, checkpointed or changed. It must not run while a
// Run is using the Record.
func (s *Record) CloseSegment(why core.CompactionWhy, segment core.Segment, tail []models.Message, compaction *core.Compaction) (core.Segment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(segment.Merged) > 0 {
		return core.Segment{}, models.ErrorOf(models.CodeInvalidArgument, "record: a merged Segment is closed with MergeSegments")
	}
	number, err := s.segments.numberFor(segment.Number)
	if err != nil {
		return core.Segment{}, err
	}
	segment.Number = number
	return s.closeInto(why, segment, newContext{numbers: append(slices.Clone(s.segments.used), number), tail: tail}, compaction)
}

// MergeSegments replaces the oldest Segments of the Context with one merged
// Segment, in one step: it closes merged as CloseSegment does, which names the
// Segments it stands for in Merged, and appends the Checkpoint whose Context is
// merged, then the Segments after the replaced ones, then tail, which is the
// Record's own tail (Tail) with whatever the caller does to Messages it keeps,
// such as clearing the usage they reported. replaces are the numbers of the
// Context's first Segments, in order, that merged takes the place of; the first
// of them may itself be a merged Segment. merged's Number is NextSegment when it
// is 0. The replaced Segments stay in the log. When it returns an error,
// nothing was closed or checkpointed.
//
// It must not run while a Run is using the Record.
func (s *Record) MergeSegments(why core.CompactionWhy, merged core.Segment, replaces []int, tail []models.Message, compaction *core.Compaction) (core.Segment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.segments.checkReplaced(merged.Merged, replaces); err != nil {
		return core.Segment{}, err
	}
	number, err := s.segments.numberFor(merged.Number)
	if err != nil {
		return core.Segment{}, err
	}
	merged.Number = number
	return s.closeInto(why, merged, newContext{numbers: append([]int{number}, s.segments.used[len(replaces):]...), tail: tail}, compaction)
}

// newContext is what a Checkpoint makes the Context: the Segments of numbers, in
// that order, and then tail.
type newContext struct {
	numbers []int
	tail    []models.Message
}

// closeInto closes segment and makes the Context next, which lists it.
func (s *Record) closeInto(why core.CompactionWhy, segment core.Segment, next newContext, compaction *core.Compaction) (core.Segment, error) {
	if err := s.segments.check(next.numbers, segment); err != nil {
		return core.Segment{}, err
	}
	closed := s.writeSegment(segment)
	s.compact(why, next, compaction)
	return closed, nil
}

// writeSegment writes a numbered Segment, which no Checkpoint lists yet.
func (s *Record) writeSegment(segment core.Segment) core.Segment {
	segment = segment.Clone()
	segment.Rendered = len(segment.Messages)
	s.segments.add(segment)
	s.queue(core.SegmentClosed{Header: s.header(), Segment: segment.Clone()})
	return segment.Clone()
}

// compact makes the Context next, records compaction when it is not nil, and
// writes the Checkpoint. Nothing written before is rewritten: what left the
// Context stays in the store, and a load starts after it.
func (s *Record) compact(why core.CompactionWhy, next newContext, compaction *core.Compaction) {
	s.replaceContext(next.numbers, next.tail)
	if compaction != nil {
		s.compactions = append(s.compactions, *compaction)
	}
	s.queue(s.checkpoint().compacted(core.CompactionEnded{
		Header: s.header(), Instance: s.log.claim.Instance, Epoch: s.log.claim.Epoch, Why: why, Compaction: compaction,
	}))
}

// numberFor is the number a new Segment that asks for asked gets: the next one
// for 0.
func (b *segmentBook) numberFor(asked int) (int, error) {
	if asked == 0 {
		return b.max + 1, nil
	}
	if _, taken := b.closed[asked]; taken {
		return 0, errorf(models.CodeInvalidArgument, "record: segment %d is already closed", asked)
	}
	if asked < 0 {
		return 0, errorf(models.CodeInvalidArgument, "record: a Segment cannot have the number %d", asked)
	}
	return asked, nil
}

// check says whether numbers can be a Context's Segments once pending is closed
// too: each is closed, and they ascend, so none repeats and the Context follows
// the order the Segments were closed in. The one exception is a merged Segment:
// the Context holds at most one, and it comes first, whatever its number.
func (b *segmentBook) check(numbers []int, pending core.Segment) error {
	var first core.Segment
	for i, number := range numbers {
		segment, ok := b.closed[number]
		if number == pending.Number {
			segment, ok = pending, true
		}
		if !ok {
			return errorf(models.CodeInvalidArgument, "record: segment %d is not closed", number)
		}
		if i == 0 {
			first = segment
		}
		if err := checkListed(numbers, i, segment, first); err != nil {
			return err
		}
	}
	return nil
}

// checkListed says whether segment, the Segment of numbers[i], can be listed
// there, after first, the Segment of numbers[0].
func checkListed(numbers []int, i int, segment, first core.Segment) error {
	switch {
	case i == 0:
		return nil
	case len(segment.Merged) > 0:
		return errorf(models.CodeInvalidArgument, "record: segment %d is merged; a merged segment comes first", numbers[i])
	case i == 1 && len(first.Merged) > 0:
		return nil
	}
	return checkAscending(numbers[i], numbers[i-1])
}

// checkAscending says whether a Segment number can follow previous in a
// Context's Segments.
func checkAscending(number, previous int) error {
	switch {
	case number == previous:
		return errorf(models.CodeInvalidArgument, "record: segment %d is listed twice", number)
	case number < previous:
		return errorf(models.CodeInvalidArgument, "record: segment %d is listed after segment %d; list them in ascending order", number, previous)
	}
	return nil
}

// checkReplaced refuses a merge that does not say which Segments it stands for,
// or whose replaces are not the Context's first ones.
func (b *segmentBook) checkReplaced(standsFor []core.MergedSegment, replaces []int) error {
	if len(standsFor) == 0 || len(replaces) == 0 {
		return models.ErrorOf(models.CodeInvalidArgument, "record: a merge names the Segments it stands for and the ones it replaces")
	}
	if len(replaces) > len(b.used) || !slices.Equal(replaces, b.used[:len(replaces)]) {
		return errorf(models.CodeInvalidArgument, "record: a merge replaces the first Segments of the Context %v, not %v", b.used, replaces)
	}
	return nil
}
