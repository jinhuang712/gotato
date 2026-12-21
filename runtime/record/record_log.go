package record

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// startLog turns the Record's log on, with the Record's current state as its
// first Event, session_created, a Checkpoint. A Record keeps no pending
// Events until then, so one that is never stored does not grow.
func (s *Record) startLog() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logging = true
	s.pending = nil
	s.events, s.eventHead = nil, 0
	s.last = 0
	if s.epoch == "" {
		s.epoch = newEpoch()
	}
	// The Segments the Context starts with are stored once, each as its own
	// Entry after this Checkpoint, so session_created holds the tail alone.
	tail := cloneMessages(s.messages[min(s.prefixLen(), len(s.messages)):])
	created := core.SessionCreated{
		Header:      s.header(),
		CreatedAt:   s.createdAt,
		RecordEpoch: s.epoch,
		Messages:    tail,
		Metadata:    maps.Clone(s.metadata),
		Compactions: slices.Clone(s.compactions),
		LoadedTools: slices.Clone(s.loaded),
		Segments:    slices.Clone(s.used),
		Tail:        tailPositions(tail, s.positions),
		Runs:        s.baseRuns + len(s.runs),
		Usage:       s.usage,
		LastRunEnd:  s.lastRunEnd,
	}
	created.Time = s.createdAt
	if s.parentID != "" {
		created.ForkedFrom = &core.ForkedFrom{SessionID: models.SessionID(s.parentID), Number: s.parentSeq}
	}
	s.number(created)
	for _, number := range s.used {
		s.number(core.SegmentClosed{Header: s.header(), Segment: s.closed[number].Clone()})
	}
}

// takePending returns the Entries of the pending Events, numbered from
// head+1, the Events themselves, and the Header the store keeps once they are
// written, and clears them. The log a clone copied goes first (copiedLog). The
// Record's head moves only when stored confirms the write.
func (s *Record) takePending() ([]Entry, []core.Event, Header, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pending) == 0 {
		return nil, nil, Header{}, nil
	}
	entries, events, err := s.copiedLog()
	if err != nil {
		return nil, nil, Header{}, err
	}
	entries = slices.Grow(entries, len(s.pending))
	for _, event := range s.pending {
		entry, err := entryOf(event, s.instance)
		if err != nil {
			return nil, nil, Header{}, err
		}
		if at := s.head + uint64(len(entries)) + 1; entry.Seq != at {
			return nil, nil, Header{}, models.ErrorOf(models.CodeInternalInvariant, fmt.Sprintf("record: Event %d queued at position %d", entry.Seq, at))
		}
		entries = append(entries, entry)
	}
	events = append(events, s.pending...)
	s.pending, s.copied = nil, nil
	return entries, events, Header{Epoch: s.epoch, Info: s.infoLocked()}, nil
}

// stored records that the store now holds every Entry up to seq.
func (s *Record) stored(seq uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.head = max(s.head, seq)
	s.spilled.trim(s.head, defaultSpillCacheBytes)
}

// Head returns the Seq of the last Entry the store holds for this Record, or
// 0 when the Record has never been stored.
func (s *Record) Head() uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.head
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
	s.used = nil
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
	s := &Record{eventLimit: defaultEventLimit, now: time.Now, metadata: map[string]string{}, retainRead: retain, closed: map[int]core.Segment{}, positions: map[models.MessageID]core.MessagePosition{}, lastToolIdx: -1}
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
	s.cutOff = slices.Clone(s.messages[before:])
	s.messages = repair(s.messages, s.started, prefixLen)
	s.started = nil
	s.head = entries[len(entries)-1].Seq
	s.last = s.head
	s.logging = true
	return s, nil
}

// applySegments folds the segment_closed Entries from before a Checkpoint
// into s.
func applySegments(s *Record, segments []Entry) error {
	for _, entry := range segments {
		if entry.Kind != core.EventKindSegmentClosed {
			return models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: entry %d (%s) is not a segment_closed Entry", entry.Seq, entry.Kind))
		}
		if err := s.apply(entry); err != nil {
			return err
		}
	}
	return nil
}

// applyLog folds entries, in Seq order, into s.
func applyLog(s *Record, entries []Entry) error {
	for i, entry := range entries {
		if i > 0 && entry.Seq <= entries[i-1].Seq {
			return models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: entry %d follows entry %d", entry.Seq, entries[i-1].Seq))
		}
		if err := s.apply(entry); err != nil {
			return err
		}
		s.updatedAt = entry.At
	}
	return nil
}

// apply folds one Entry into the Record's state, as a rebuild does. The
// caller has the Record to itself.
func (s *Record) apply(entry Entry) error {
	event, err := core.UnmarshalEvent(entry.Data)
	if err != nil {
		return models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: entry %d (%s): %v", entry.Seq, entry.Kind, err))
	}
	if _, unknown := event.(core.UnknownEvent); unknown {
		return models.ErrorOf(models.CodeNotSupported, fmt.Sprintf("record: entry %d has unknown kind %q", entry.Seq, entry.Kind))
	}
	event = withNumber(event, entry.Seq)
	if !s.foldCheckpoint(event) && !s.foldMessage(event) && !s.foldRun(event) {
		s.foldSession(event)
	}
	at := event.Head().Time
	if at.IsZero() {
		at = entry.At
	}
	s.indexMessage(event, at)
	if s.retainRead {
		s.retain(withoutBody(event))
	}
	return nil
}

// foldCheckpoint folds a Checkpoint Event into the Record's state, and says
// whether event was one.
func (s *Record) foldCheckpoint(event core.Event) bool {
	switch e := event.(type) {
	case core.SessionCreated:
		s.id = string(e.SessionID)
		s.createdAt = e.CreatedAt
		s.epoch = e.RecordEpoch
		s.parentID, s.parentSeq = "", 0
		if e.ForkedFrom != nil {
			s.parentID, s.parentSeq = string(e.ForkedFrom.SessionID), e.ForkedFrom.Number
		}
		s.restore(checkpointState{messages: e.Messages, metadata: e.Metadata, compactions: e.Compactions, loaded: e.LoadedTools, segments: e.Segments, tail: e.Tail})
		s.restoreTotals(e.Runs, e.Usage, e.LastRunEnd)
	case core.CompactionEnded:
		if s.id == "" {
			// A load that starts at this Checkpoint has not read session_created.
			s.id = string(e.SessionID)
		}
		s.restore(checkpointState{messages: e.Messages, metadata: e.Metadata, compactions: e.History, loaded: e.LoadedTools, segments: e.Segments, tail: e.Tail})
		s.restoreTotals(e.Runs, e.Usage, e.LastRunEnd)
		s.notices = slices.Clone(e.Notices)
		s.running = e.Running
		if e.Instance != "" {
			// The writer that holds the Session writes its Checkpoint, so the
			// Session is busy until a session_released after it says otherwise.
			s.claim = Claim{Instance: e.Instance, Epoch: e.Epoch}
			s.busy = true
		}
	case core.SessionRewound:
		s.foldRewound(e)
	default:
		return false
	}
	return true
}

// foldMessage folds an Event that commits or queues a Message, or keeps a
// part of a reply, into the Record's state, and says whether event was one.
func (s *Record) foldMessage(event core.Event) bool {
	switch e := event.(type) {
	case core.MessageQueued:
		s.foldQueued(e)
	case core.MessageCommitted:
		s.addMessage(e.Message)
		s.foldQueued(e)
	case core.NoticeCommitted:
		s.addMessage(e.Message)
		s.foldNotice(e)
	case core.NoticeQueued, core.MessageDropped:
		s.foldNotice(e)
		s.foldQueued(e)
	case core.ReplyEnded:
		s.addMessage(e.Message)
		if len(e.Message.ToolCalls) > 0 {
			s.lastToolIdx = len(s.messages) - 1
		}
	case core.ReplyCutOff:
		s.addMessage(e.Message)
	case core.ToolResultCommitted:
		s.addMessage(e.Message)
	case core.ReplyPartKept:
		s.addPart(replyPart{RunID: e.RunID, MessageID: e.MessageID, Text: e.Text, Reasoning: e.Reasoning})
	default:
		return false
	}
	return true
}

// foldRun folds an Event of a Run or of its Tools into the Record's state, and
// says whether event was one.
func (s *Record) foldRun(event core.Event) bool {
	switch e := event.(type) {
	case core.ToolStarted:
		if s.started == nil {
			s.started = map[startedCall]bool{}
		}
		s.started[startedCall{msgIdx: s.lastToolIdx, call: e.CallID}] = true
	case core.ToolLoaded:
		s.load(e.ToolID)
	case core.ToolUnloaded:
		s.unload(e.ToolID)
	case core.RunStarted:
		s.runs = append(s.runs, runStarted(e))
		s.running = e.RunID
	case core.RunEnded:
		s.endRun(runEnded(e))
		// A reply of a Run that ended and left parts but no Message was
		// refused, by a limit for one: it is not part of the history.
		s.dropParts(e.RunID)
	default:
		return false
	}
	return true
}

// foldSession folds an Event of the Session itself, its Segments, Metadata or
// Claim, into the Record's state.
func (s *Record) foldSession(event core.Event) {
	switch e := event.(type) {
	case core.SegmentClosed:
		s.closeLocked(e.Segment)
	case core.MetadataChanged:
		s.applyMetadataLocked(e.Key, e.Value)
	case core.SessionClaimed:
		s.claim = Claim{Instance: e.Instance, Epoch: e.Epoch}
		s.busy = true
	case core.SessionReleased:
		s.busy = false
	}
}

// checkpointState is the state a Checkpoint (session_created or
// compaction_ended) holds that restore sets.
type checkpointState struct {
	messages    []models.Message
	metadata    map[string]string
	compactions []core.Compaction
	loaded      []string
	segments    []int
	tail        []core.MessagePosition
}

// restore sets the state a Checkpoint (session_created or compaction_ended)
// holds, and forgets what was in flight before it.
func (s *Record) restore(state checkpointState) {
	s.messages = state.messages
	s.metadata = state.metadata
	if s.metadata == nil {
		s.metadata = map[string]string{}
	}
	s.compactions = state.compactions
	s.loaded = slices.Clone(state.loaded)
	s.startContext(state.segments, state.tail)
	s.started = nil
	s.lastToolIdx = lastToolCallIndex(s.messages)
	s.openParts = nil
}

// restoreTotals sets the totals a Checkpoint holds. The Runs it counts that
// the rebuild has not read are counted in baseRuns: all of them for a load that
// starts at the Checkpoint, none for a rebuild of the whole log.
func (s *Record) restoreTotals(runs int, usage models.Usage, lastRunEnd time.Time) {
	s.baseRuns = runs - len(s.runs)
	s.usage = usage
	s.lastRunEnd = lastRunEnd.UTC()
}

// startContext begins the Context a Checkpoint holds: the Segments it lists,
// whose Messages resolveSegments puts in front once the load has read them,
// and the positions of the Messages it keeps.
func (s *Record) startContext(segments []int, tail []core.MessagePosition) {
	s.used = slices.Clone(segments)
	s.positions = map[models.MessageID]core.MessagePosition{}
	for _, position := range tail {
		s.positions[position.ID] = position
	}
}

func (s *Record) addMessage(message models.Message) {
	s.closeParts(message.ID)
	s.messages = append(s.messages, message)
}

// addPart collects a part of a reply that was streaming. The caller holds the
// lock.
func (s *Record) addPart(part replyPart) {
	for i := range s.openParts {
		if s.openParts[i].MessageID == part.MessageID {
			s.openParts[i].Text += part.Text
			s.openParts[i].Reasoning += part.Reasoning
			return
		}
	}
	s.openParts = append(s.openParts, part)
}

// dropParts forgets the parts of the replies of a Run that ended. The caller
// holds the lock.
func (s *Record) dropParts(runID models.RunID) {
	s.openParts = slices.DeleteFunc(s.openParts, func(part replyPart) bool { return part.RunID == runID })
}

// closeParts ends the streaming replies whose Message never arrived, but the
// one with ID committed, as cut-off replies with the text they streamed. The
// caller holds the lock.
func (s *Record) closeParts(committed models.MessageID) {
	for _, part := range s.openParts {
		if part.MessageID == committed || part.Text == "" {
			continue
		}
		s.messages = append(s.messages, models.Message{
			ID: part.MessageID, RunID: part.RunID, Role: models.RoleAssistant, StopReason: models.StopReasonCutOff,
			Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: part.Text}},
		})
	}
	s.openParts = nil
}
