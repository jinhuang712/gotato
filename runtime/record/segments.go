package record

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// segmentBook is the Segments a Record has seen closed, which of them the
// Context starts with, and where the Messages after them were committed. The
// Record's lock guards it.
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

// prefixLen is how many of the Record's Messages the used Segments render.
func (b *segmentBook) prefixLen() int {
	n := 0
	for _, number := range b.used {
		n += len(b.closed[number].Messages)
	}
	return n
}

// startContext begins the Context a Checkpoint holds: the Segments it lists,
// whose Messages resolveSegments puts in front once the load has read them,
// and the positions of the Messages it keeps.
func (b *segmentBook) startContext(segments []int, tail []core.MessagePosition) {
	b.used = slices.Clone(segments)
	b.keepPositions(tail)
}

// keepPositions narrows the positions to kept.
func (b *segmentBook) keepPositions(kept []core.MessagePosition) {
	b.positions = map[models.MessageID]core.MessagePosition{}
	for _, position := range kept {
		b.positions[position.ID] = position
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
	return s.segmentsLocked()
}

func (s *Record) segmentsLocked() []core.Segment {
	if len(s.segments.used) == 0 {
		return nil
	}
	out := make([]core.Segment, len(s.segments.used))
	for i, number := range s.segments.used {
		out[i] = s.segments.closed[number].Clone()
	}
	return out
}

// NextSegment returns the number the next Segment closed in this Record gets.
func (s *Record) NextSegment() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.segments.max + 1
}

func (s *Record) maxSegmentNumber() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.segments.max
}

// Tail returns the Messages after the Segments' own: what the Session has
// committed since the last Checkpoint, and the Messages that Checkpoint kept.
// A Record with no Segments returns all its Messages.
func (s *Record) Tail() []models.Message {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneMessages(s.messages[min(s.segments.prefixLen(), len(s.messages)):])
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

// positionTimes returns the positions a fork keeps: the times only, since an
// Entry number means something in the parent's Record alone.
func (s *Record) positionTimes() map[models.MessageID]core.MessagePosition {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[models.MessageID]core.MessagePosition, len(s.segments.positions))
	for id, position := range s.segments.positions {
		position.Number = 0
		out[id] = position
	}
	return out
}

// inheritSegments makes the Segments of a parent's Context the fork's own.
// A Segment keeps its number, and names the parent's Session in its Source,
// unless it already names an earlier one. The caller has the Record to itself.
func (s *Record) inheritSegments(parentID, parentEpoch string, segments []core.Segment, maxNumber int, positions map[models.MessageID]core.MessagePosition) {
	s.segments.closed = map[int]core.Segment{}
	s.segments.used = nil
	for _, segment := range segments {
		if segment.Source.SessionID == "" {
			segment.Source.SessionID = models.SessionID(parentID)
			segment.Source.RecordEpoch = parentEpoch
		}
		for i := range segment.Merged {
			if segment.Merged[i].Source.SessionID == "" {
				segment.Merged[i].Source.SessionID = models.SessionID(parentID)
				segment.Merged[i].Source.RecordEpoch = parentEpoch
			}
		}
		s.segments.closed[segment.Number] = segment
		s.segments.used = append(s.segments.used, segment.Number)
	}
	s.segments.max = maxNumber
	s.segments.positions = positions
}

// closeSegment records a Segment a compaction closed: it appends a
// segment_closed Event that holds the Segment once, with the Messages that
// render it, and returns the Segment as recorded. The Segment's Number is
// NextSegment when it is 0. The Segment is not part of the Context until a
// Checkpoint lists it (checkpointSegments). Its Messages are never rewritten:
// the provider's prompt cache reads their bytes.
//
// A Segment closed alone, with no Checkpoint after it, is stored and listed by
// nothing. That is harmless: a load reads it and leaves it out of the Context,
// and its number is never given to another Segment. A compaction that wants
// the Segment in the Context closes and lists it in one step
// (CloseSegment), so no write holds the one without the other.
func (s *Record) closeSegment(segment core.Segment) (core.Segment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeSegmentLocked(segment)
}

func (s *Record) closeSegmentLocked(segment core.Segment) (core.Segment, error) {
	if segment.Number == 0 {
		segment.Number = s.segments.max + 1
	}
	if _, taken := s.segments.closed[segment.Number]; taken || segment.Number < 0 {
		return core.Segment{}, models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: segment %d is already closed", segment.Number))
	}
	segment = segment.Clone()
	segment.Rendered = len(segment.Messages)
	s.segments.add(segment)
	s.touch()
	s.emit(core.SegmentClosed{Header: s.header(), Segment: segment.Clone()})
	return segment.Clone(), nil
}

// checkpointSegments replaces the Context with the Segments listed by number,
// which must be closed already (closeSegment), in ascending order and each
// once, followed by tail, and appends the compaction_ended Checkpoint that
// holds it. The Checkpoint stores the numbers and tail, not the Segments'
// Messages, which stay where closeSegment wrote them. compaction is recorded
// when it is not nil. Nothing written before is rewritten, and it must not
// run while a Run is using the Record.
func (s *Record) checkpointSegments(why core.CompactionWhy, numbers []int, tail []models.Message, compaction *core.Compaction) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.checkpointSegmentsLocked(why, numbers, tail, compaction)
}

// CloseSegment closes segment (closeSegment) and, in the same step, appends
// the Checkpoint whose Context is every Segment the Context holds now, in
// order, then the new one, then tail (checkpointSegments). It lists the
// Segments itself, so none can be dropped or moved by the caller. Both Events
// are queued under one lock, so no write holds the Segment without the
// Checkpoint that lists it.
//
// When compaction is not nil, it is recorded in the Checkpoint. When it returns
// an error, nothing was closed, checkpointed or changed. It must not run while a
// Run is using the Record.
func (s *Record) CloseSegment(why core.CompactionWhy, segment core.Segment, tail []models.Message, compaction *core.Compaction) (core.Segment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	number := segment.Number
	if number == 0 {
		number = s.segments.max + 1
	}
	if _, taken := s.segments.closed[number]; taken || number < 0 {
		return core.Segment{}, models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: segment %d is already closed", number))
	}
	if len(segment.Merged) > 0 {
		return core.Segment{}, models.ErrorOf(models.CodeInvalidArgument, "record: a merged Segment is closed with MergeSegments")
	}
	numbers := append(slices.Clone(s.segments.used), number)
	if err := s.checkNumbersLocked(numbers, &core.Segment{Number: number}); err != nil {
		return core.Segment{}, err
	}
	closed, err := s.closeSegmentLocked(segment)
	if err != nil {
		return core.Segment{}, err
	}
	if err := s.checkpointSegmentsLocked(why, numbers, tail, compaction); err != nil {
		return core.Segment{}, err
	}
	return closed, nil
}

// checkNumbersLocked says whether numbers can be a Context's Segments: each
// is closed (pending, if not nil, is about to be, so it stands in for the
// closed Segment of its number),
// and they ascend, so none repeats and the Context follows the order the
// Segments were closed in. The one exception is a merged Segment: the Context
// holds at most one, and it comes first, whatever its number.
func (s *Record) checkNumbersLocked(numbers []int, pending *core.Segment) error {
	var first core.Segment
	for i, number := range numbers {
		segment, ok := closedOrPending(s.segments.closed, pending, number)
		if !ok {
			return models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: segment %d is not closed", number))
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
		return models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: segment %d is merged; a merged segment comes first", numbers[i]))
	case i == 1 && len(first.Merged) > 0:
		return nil
	}
	return checkAscending(numbers[i], numbers[i-1])
}

// closedOrPending returns the Segment numbered number: pending, if not nil,
// stands in for the closed Segment of its number.
func closedOrPending(closed map[int]core.Segment, pending *core.Segment, number int) (core.Segment, bool) {
	if pending != nil && pending.Number == number {
		return *pending, true
	}
	segment, ok := closed[number]
	return segment, ok
}

// checkAscending says whether a Segment number can follow previous in a
// Context's Segments.
func checkAscending(number, previous int) error {
	switch {
	case number == previous:
		return models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: segment %d is listed twice", number))
	case number < previous:
		return models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: segment %d is listed after segment %d; list them in ascending order", number, previous))
	}
	return nil
}

// MergeSegments replaces the oldest Segments of the Context with one merged
// Segment, in one step: it closes merged (closeSegment), which names the
// Segments it stands for in Merged, and appends the Checkpoint whose Context is
// merged, then the Segments after the replaced ones, then tail, which is the
// Record's own tail (Tail) with whatever the caller does to Messages it keeps,
// such as clearing the usage they reported. replaces are the numbers of the
// Context's first Segments, in order, that merged takes the place of; the first of them may
// itself be a merged Segment. merged's Number is NextSegment when it is 0. The
// replaced Segments stay in the log. When it returns an error, nothing was
// closed or checkpointed.
//
// It must not run while a Run is using the Record.
func (s *Record) MergeSegments(why core.CompactionWhy, merged core.Segment, replaces []int, tail []models.Message, compaction *core.Compaction) (core.Segment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkReplacedLocked(merged.Merged, replaces); err != nil {
		return core.Segment{}, err
	}
	if merged.Number == 0 {
		merged.Number = s.segments.max + 1
	}
	if _, taken := s.segments.closed[merged.Number]; taken || merged.Number < 0 {
		return core.Segment{}, models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: segment %d is already closed", merged.Number))
	}
	numbers := append([]int{merged.Number}, s.segments.used[len(replaces):]...)
	// Checked as it will be listed: the merged Segment first.
	if err := s.checkNumbersLocked(numbers, &merged); err != nil {
		return core.Segment{}, err
	}
	closed, err := s.closeSegmentLocked(merged)
	if err != nil {
		return core.Segment{}, err
	}
	if err := s.checkpointSegmentsLocked(why, numbers, tail, compaction); err != nil {
		return core.Segment{}, err
	}
	return closed, nil
}

// checkReplacedLocked refuses a merge that does not say which Segments it
// stands for, or whose replaces are not the Context's first ones.
func (s *Record) checkReplacedLocked(standsFor []core.MergedSegment, replaces []int) error {
	if len(standsFor) == 0 || len(replaces) == 0 {
		return models.ErrorOf(models.CodeInvalidArgument, "record: a merge names the Segments it stands for and the ones it replaces")
	}
	if len(replaces) > len(s.segments.used) || !slices.Equal(replaces, s.segments.used[:len(replaces)]) {
		return models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: a merge replaces the first Segments of the Context %v, not %v", s.segments.used, replaces))
	}
	return nil
}

func (s *Record) checkpointSegmentsLocked(why core.CompactionWhy, numbers []int, tail []models.Message, compaction *core.Compaction) error {
	if err := s.checkNumbersLocked(numbers, nil); err != nil {
		return err
	}
	var prefix []models.Message
	for _, number := range numbers {
		prefix = append(prefix, cloneMessages(s.segments.closed[number].Messages)...)
	}
	s.segments.used = slices.Clone(numbers)
	s.messages = append(prefix, cloneMessages(tail)...)
	s.checkpointLocked(why, tail, compaction)
	return nil
}

// checkpointLocked records the Checkpoint of a Context whose Messages after
// the Segments are tail: it narrows the positions to the tail, records the
// compaction, and queues the Event. The caller holds the lock and has set
// messages and used.
func (s *Record) checkpointLocked(why core.CompactionWhy, tail []models.Message, compaction *core.Compaction) {
	kept := tailPositions(tail, s.segments.positions)
	s.segments.keepPositions(kept)
	if compaction != nil {
		s.compactions = append(s.compactions, *compaction)
	}
	s.touch()
	s.emit(core.CompactionEnded{
		Header: s.header(), Instance: s.log.claim.Instance, Epoch: s.log.claim.Epoch, Why: why, Compaction: compaction, History: slices.Clone(s.compactions),
		Messages: cloneMessages(tail), Segments: slices.Clone(s.segments.used), Tail: kept,
		Metadata: maps.Clone(s.metadata),
		Runs:     s.totals.count(), Usage: s.totals.usage, LastRunEnd: s.totals.lastRunEnd, Running: s.totals.running, Notices: slices.Clone(s.notices),
	})
}

// tailPositions lists the positions known for messages, in order.
func tailPositions(messages []models.Message, known map[models.MessageID]core.MessagePosition) []core.MessagePosition {
	var out []core.MessagePosition
	for _, message := range messages {
		if position, ok := known[message.ID]; ok && message.ID != "" {
			out = append(out, position)
		}
	}
	return out
}

// resolveSegments puts the rendered Messages of the Segments a Checkpoint
// listed in front of the Messages read since, once a load has seen every
// segment_closed Entry, and returns how many Messages were prepended.
// The caller has the Record to itself.
func (s *Record) resolveSegments() (int, error) {
	if len(s.segments.used) == 0 {
		return 0, nil
	}
	var prefix []models.Message
	for _, number := range s.segments.used {
		segment, ok := s.segments.closed[number]
		if !ok {
			return 0, models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: the checkpoint uses segment %d, which the log does not hold", number))
		}
		prefix = append(prefix, cloneMessages(segment.Messages)...)
	}
	s.messages = append(prefix, s.messages...)
	return len(prefix), nil
}
