package record

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/models"
)

// Segments returns the Segments the Context starts with, in order, with the
// Messages that render them. They are the Segments the last Checkpoint uses;
// a Segment that was closed and left out of it (merged into a later one) is
// still in the log and is not listed.
func (s *Record) Segments() []gotato.Segment {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.segmentsLocked()
}

func (s *Record) segmentsLocked() []gotato.Segment {
	if len(s.used) == 0 {
		return nil
	}
	out := make([]gotato.Segment, len(s.used))
	for i, number := range s.used {
		out[i] = s.closed[number].Clone()
	}
	return out
}

// NextSegment returns the number the next Segment closed in this Record gets.
func (s *Record) NextSegment() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.maxSegment + 1
}

func (s *Record) maxSegmentNumber() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.maxSegment
}

// prefixLen is how many of the Record's Messages the used Segments render.
// The caller holds the lock.
func (s *Record) prefixLen() int {
	n := 0
	for _, number := range s.used {
		n += len(s.closed[number].Messages)
	}
	return n
}

// Tail returns the Messages after the Segments' own: what the Session has
// committed since the last Checkpoint, and the Messages that Checkpoint kept.
// A Record with no Segments returns all its Messages.
func (s *Record) Tail() []models.Message {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneMessages(s.messages[min(s.prefixLen(), len(s.messages)):])
}

// Position says where the Record committed a Message since its last
// Checkpoint: the Entry's number and the time. ok is false for a Message the
// Record has no position for, such as one that came before the Checkpoint and
// was not kept, or one that is not stored yet.
func (s *Record) Position(id models.MessageID) (position gotato.MessagePosition, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	position, ok = s.positions[id]
	return position, ok
}

// positionTimes returns the positions a fork keeps: the times only, since an
// Entry number means something in the parent's Record alone.
func (s *Record) positionTimes() map[models.MessageID]gotato.MessagePosition {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[models.MessageID]gotato.MessagePosition, len(s.positions))
	for id, position := range s.positions {
		position.Number = 0
		out[id] = position
	}
	return out
}

// inheritSegments makes the Segments of a parent's Context the fork's own.
// A Segment keeps its number, and names the parent's Session in its Source,
// unless it already names an earlier one. The caller has the Record to itself.
func (s *Record) inheritSegments(parentID, parentEpoch string, segments []gotato.Segment, maxNumber int, positions map[models.MessageID]gotato.MessagePosition) {
	s.closed = map[int]gotato.Segment{}
	s.used = nil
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
		s.closed[segment.Number] = segment
		s.used = append(s.used, segment.Number)
	}
	s.maxSegment = maxNumber
	s.positions = positions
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
func (s *Record) closeSegment(segment gotato.Segment) (gotato.Segment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeSegmentLocked(segment)
}

func (s *Record) closeSegmentLocked(segment gotato.Segment) (gotato.Segment, error) {
	if segment.Number == 0 {
		segment.Number = s.maxSegment + 1
	}
	if _, taken := s.closed[segment.Number]; taken || segment.Number < 0 {
		return gotato.Segment{}, models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: segment %d is already closed", segment.Number))
	}
	segment = segment.Clone()
	segment.Rendered = len(segment.Messages)
	s.closeLocked(segment)
	s.touch()
	s.emit(gotato.SegmentClosed{Header: s.header(), Segment: segment.Clone()})
	return segment.Clone(), nil
}

func (s *Record) closeLocked(segment gotato.Segment) {
	s.closed[segment.Number] = segment
	s.maxSegment = max(s.maxSegment, segment.Number)
}

// checkpointSegments replaces the Context with the Segments listed by number,
// which must be closed already (closeSegment), in ascending order and each
// once, followed by tail, and appends the compaction_ended Checkpoint that
// holds it. The Checkpoint stores the numbers and tail, not the Segments'
// Messages, which stay where closeSegment wrote them. compaction is recorded
// when it is not nil. Nothing written before is rewritten, and it must not
// run while a Run is using the Record.
func (s *Record) checkpointSegments(why gotato.CompactionWhy, numbers []int, tail []models.Message, compaction *gotato.Compaction) error {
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
// When compaction is not nil, the Tools it lists as loaded
// (Compaction.LoadedTools) become the Record's loaded Tools before the
// Checkpoint is queued, so the Checkpoint keeps them, and are recorded with
// the compaction; a compaction that narrows the loaded Tools needs no other
// call. When it returns an error, nothing was closed, checkpointed or changed.
// It must not run while a Run is using the Record.
func (s *Record) CloseSegment(why gotato.CompactionWhy, segment gotato.Segment, tail []models.Message, compaction *gotato.Compaction) (gotato.Segment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	number := segment.Number
	if number == 0 {
		number = s.maxSegment + 1
	}
	if _, taken := s.closed[number]; taken || number < 0 {
		return gotato.Segment{}, models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: segment %d is already closed", number))
	}
	if len(segment.Merged) > 0 {
		return gotato.Segment{}, models.ErrorOf(models.CodeInvalidArgument, "record: a merged Segment is closed with MergeSegments")
	}
	numbers := append(slices.Clone(s.used), number)
	if err := s.checkNumbersLocked(numbers, &gotato.Segment{Number: number}); err != nil {
		return gotato.Segment{}, err
	}
	closed, err := s.closeSegmentLocked(segment)
	if err != nil {
		return gotato.Segment{}, err
	}
	if compaction != nil {
		s.loaded = slices.Clone(compaction.LoadedTools)
	}
	if err := s.checkpointSegmentsLocked(why, numbers, tail, compaction); err != nil {
		return gotato.Segment{}, err
	}
	return closed, nil
}

// checkNumbersLocked says whether numbers can be a Context's Segments: each
// is closed (pending, if not nil, is about to be, so it stands in for the
// closed Segment of its number),
// and they ascend, so none repeats and the Context follows the order the
// Segments were closed in. The one exception is a merged Segment: the Context
// holds at most one, and it comes first, whatever its number.
func (s *Record) checkNumbersLocked(numbers []int, pending *gotato.Segment) error {
	var first gotato.Segment
	for i, number := range numbers {
		segment, ok := closedOrPending(s.closed, pending, number)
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
func checkListed(numbers []int, i int, segment, first gotato.Segment) error {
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
func closedOrPending(closed map[int]gotato.Segment, pending *gotato.Segment, number int) (gotato.Segment, bool) {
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
func (s *Record) MergeSegments(why gotato.CompactionWhy, merged gotato.Segment, replaces []int, tail []models.Message, compaction *gotato.Compaction) (gotato.Segment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(merged.Merged) == 0 || len(replaces) == 0 {
		return gotato.Segment{}, models.ErrorOf(models.CodeInvalidArgument, "record: a merge names the Segments it stands for and the ones it replaces")
	}
	if len(replaces) > len(s.used) || !slices.Equal(replaces, s.used[:len(replaces)]) {
		return gotato.Segment{}, models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: a merge replaces the first Segments of the Context %v, not %v", s.used, replaces))
	}
	if merged.Number == 0 {
		merged.Number = s.maxSegment + 1
	}
	if _, taken := s.closed[merged.Number]; taken || merged.Number < 0 {
		return gotato.Segment{}, models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: segment %d is already closed", merged.Number))
	}
	numbers := append([]int{merged.Number}, s.used[len(replaces):]...)
	// Checked as it will be listed: the merged Segment first.
	if err := s.checkNumbersLocked(numbers, &merged); err != nil {
		return gotato.Segment{}, err
	}
	closed, err := s.closeSegmentLocked(merged)
	if err != nil {
		return gotato.Segment{}, err
	}
	if err := s.checkpointSegmentsLocked(why, numbers, tail, compaction); err != nil {
		return gotato.Segment{}, err
	}
	return closed, nil
}

func (s *Record) checkpointSegmentsLocked(why gotato.CompactionWhy, numbers []int, tail []models.Message, compaction *gotato.Compaction) error {
	if err := s.checkNumbersLocked(numbers, nil); err != nil {
		return err
	}
	var prefix []models.Message
	for _, number := range numbers {
		prefix = append(prefix, cloneMessages(s.closed[number].Messages)...)
	}
	s.used = slices.Clone(numbers)
	s.messages = append(prefix, cloneMessages(tail)...)
	s.checkpointLocked(why, tail, compaction)
	return nil
}

// checkpointLocked records the Checkpoint of a Context whose Messages after
// the Segments are tail: it narrows the positions to the tail, records the
// compaction, and queues the Event. The caller holds the lock and has set
// messages and used.
func (s *Record) checkpointLocked(why gotato.CompactionWhy, tail []models.Message, compaction *gotato.Compaction) {
	kept := tailPositions(tail, s.positions)
	s.positions = map[models.MessageID]gotato.MessagePosition{}
	for _, position := range kept {
		s.positions[position.ID] = position
	}
	if compaction != nil {
		s.compactions = append(s.compactions, *compaction)
	}
	s.touch()
	s.emit(gotato.CompactionEnded{
		Header: s.header(), Instance: s.claim.Instance, Epoch: s.claim.Epoch, Why: why, Compaction: compaction, History: slices.Clone(s.compactions),
		Messages: cloneMessages(tail), Segments: slices.Clone(s.used), Tail: kept,
		Metadata: maps.Clone(s.metadata), LoadedTools: slices.Clone(s.loaded),
		Runs: s.baseRuns + len(s.runs), Usage: s.usage, LastRunEnd: s.lastRunEnd, Running: s.running, Notices: slices.Clone(s.notices),
	})
}

// tailPositions lists the positions known for messages, in order.
func tailPositions(messages []models.Message, known map[models.MessageID]gotato.MessagePosition) []gotato.MessagePosition {
	var out []gotato.MessagePosition
	for _, message := range messages {
		if position, ok := known[message.ID]; ok && message.ID != "" {
			out = append(out, position)
		}
	}
	return out
}

// indexMessage notes where a Message was committed when event carries one.
// The caller holds the lock.
func (s *Record) indexMessage(event gotato.Event, at time.Time) {
	message, ok := messageOf(event)
	if !ok || message.ID == "" {
		return
	}
	s.positions[message.ID] = gotato.MessagePosition{ID: message.ID, Number: event.Head().Number, Time: at}
}

// resolveSegments puts the rendered Messages of the Segments a Checkpoint
// listed in front of the Messages read since, once a load has seen every
// segment_closed Entry. The caller has the Record to itself.
func (s *Record) resolveSegments() error {
	if len(s.used) == 0 {
		return nil
	}
	var prefix []models.Message
	for _, number := range s.used {
		segment, ok := s.closed[number]
		if !ok {
			return models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: the checkpoint uses segment %d, which the log does not hold", number))
		}
		prefix = append(prefix, cloneMessages(segment.Messages)...)
	}
	s.messages = append(prefix, s.messages...)
	return nil
}
