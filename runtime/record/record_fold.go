package record

import (
	"fmt"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// This file folds Events into a Record's state: those of a log that is read
// (apply), and those a live Session writes (foldLive).

// replayState is what reading a log collects: what the rebuild itself needs
// while it goes on, and what the last writer left unsettled, for the one that
// takes the Record over. The Record's lock guards it.
type replayState struct {
	// retainRead says Events read from a log are kept in the window.
	retainRead bool
	// started and openParts hold, while a log is read, the Tool calls that
	// started (scoped to their assistant message index, lastToolIdx) and the
	// replies that were streaming, for repair.
	started     map[startedCall]bool
	lastToolIdx int
	openParts   []replyPart
	// cutOff holds the Cut-off replies that reading a log made out of the
	// parts of replies whose Messages never arrived.
	cutOff []models.Message
	// queued are the user messages queued (message_queued) and neither
	// committed nor dropped in the facts read since the last Checkpoint, for
	// the Writer that takes the Record over to drop (takeOver).
	queued []core.MessageQueued
}

// replyPart is the text and reasoning a streaming reply produced, collected
// while a log is read.
type replyPart struct {
	RunID     models.RunID
	MessageID models.MessageID
	Text      string
	Reasoning string
}

// addPart collects a part of a reply that was streaming.
func (r *replayState) addPart(part replyPart) {
	for i := range r.openParts {
		if r.openParts[i].MessageID == part.MessageID {
			r.openParts[i].Text += part.Text
			r.openParts[i].Reasoning += part.Reasoning
			return
		}
	}
	r.openParts = append(r.openParts, part)
}

// dropParts forgets the parts of the replies of a Run that ended.
func (r *replayState) dropParts(runID models.RunID) {
	r.openParts = slices.DeleteFunc(r.openParts, func(part replyPart) bool { return part.RunID == runID })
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
	s.segments.indexMessage(event, at)
	if s.replay.retainRead {
		s.window.retain(withoutBody(event))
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
		s.restore(checkpointState{messages: e.Messages, metadata: e.Metadata, compactions: e.Compactions, segments: e.Segments, tail: e.Tail})
		s.restoreTotals(e.Runs, e.Usage, e.LastRunEnd)
	case core.CompactionEnded:
		if s.id == "" {
			// A load that starts at this Checkpoint has not read session_created.
			s.id = string(e.SessionID)
		}
		s.restore(checkpointState{messages: e.Messages, metadata: e.Metadata, compactions: e.History, segments: e.Segments, tail: e.Tail})
		s.restoreTotals(e.Runs, e.Usage, e.LastRunEnd)
		s.notices = slices.Clone(e.Notices)
		s.totals.running = e.Running
		if e.Instance != "" {
			// The writer that holds the Session writes its Checkpoint, so the
			// Session is busy until a session_released after it says otherwise.
			s.log.claim = Claim{Instance: e.Instance, Epoch: e.Epoch}
			s.log.busy = true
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
			s.replay.lastToolIdx = len(s.messages) - 1
		}
	case core.ReplyCutOff:
		s.addMessage(e.Message)
	case core.ToolResultCommitted:
		s.addMessage(e.Message)
	case core.ReplyPartKept:
		s.replay.addPart(replyPart{RunID: e.RunID, MessageID: e.MessageID, Text: e.Text, Reasoning: e.Reasoning})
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
		if s.replay.started == nil {
			s.replay.started = map[startedCall]bool{}
		}
		s.replay.started[startedCall{msgIdx: s.replay.lastToolIdx, call: e.CallID}] = true
	case core.RunStarted:
		s.totals.runs = append(s.totals.runs, runStarted(e))
		s.totals.running = e.RunID
	case core.RunEnded:
		s.endRun(runEnded(e))
		// A reply of a Run that ended and left parts but no Message was
		// refused, by a limit for one: it is not part of the history.
		s.replay.dropParts(e.RunID)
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
		s.segments.add(e.Segment)
	case core.MetadataChanged:
		s.applyMetadataLocked(e.Key, e.Value)
	case core.SessionClaimed:
		s.log.claim = Claim{Instance: e.Instance, Epoch: e.Epoch}
		s.log.busy = true
	case core.SessionReleased:
		s.log.busy = false
	}
}

// checkpointState is the state a Checkpoint (session_created or
// compaction_ended) holds that restore sets.
type checkpointState struct {
	messages    []models.Message
	metadata    map[string]string
	compactions []core.Compaction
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
	s.segments.startContext(state.segments, state.tail)
	s.replay.started = nil
	s.replay.lastToolIdx = lastToolCallIndex(s.messages)
	s.replay.openParts = nil
}

// restoreTotals sets the totals a Checkpoint holds. The Runs it counts that
// the rebuild has not read are counted in baseRuns: all of them for a load that
// starts at the Checkpoint, none for a rebuild of the whole log.
func (s *Record) restoreTotals(runs int, usage models.Usage, lastRunEnd time.Time) {
	s.totals.baseRuns = runs - len(s.totals.runs)
	s.totals.usage = usage
	s.totals.lastRunEnd = lastRunEnd.UTC()
}

func (s *Record) addMessage(message models.Message) {
	s.closeParts(message.ID)
	s.messages = append(s.messages, message)
}

// closeParts ends the streaming replies whose Message never arrived, but the
// one with ID committed, as cut-off replies with the text they streamed. The
// caller holds the lock.
func (s *Record) closeParts(committed models.MessageID) {
	for _, part := range s.replay.openParts {
		if part.MessageID == committed || part.Text == "" {
			continue
		}
		s.messages = append(s.messages, models.Message{
			ID: part.MessageID, RunID: part.RunID, Role: models.RoleAssistant, StopReason: models.StopReasonCutOff,
			Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: part.Text}},
		})
	}
	s.replay.openParts = nil
}

// foldQueued applies what a message Event says about the messages queued and
// not yet resolved. The caller holds the lock.
func (s *Record) foldQueued(event core.Event) {
	switch e := event.(type) {
	case core.MessageQueued:
		s.replay.queued = append(s.replay.queued, e)
	case core.MessageCommitted:
		s.replay.queued = slices.DeleteFunc(s.replay.queued, func(q core.MessageQueued) bool { return q.MessageID == e.Message.ID })
	case core.MessageDropped:
		s.replay.queued = slices.DeleteFunc(s.replay.queued, func(q core.MessageQueued) bool { return q.MessageID == e.MessageID })
	}
}

// foldNotice applies what a notice Event says about the pending notices. The
// caller holds the lock.
func (s *Record) foldNotice(event core.Event) {
	switch e := event.(type) {
	case core.NoticeQueued:
		// Only a service's notice is durable. Gotato's own, such as time_away,
		// is worked out afresh at each Run start, so keeping one would only
		// risk a stale or a duplicate.
		if e.Source != models.NoticeSourceService {
			return
		}
		s.notices = append(s.notices, core.PendingNotice{MessageID: e.MessageID, Kind: e.NoticeKind, Source: e.Source, Text: e.Text, Number: e.Number})
	case core.NoticeCommitted:
		s.notices = slices.DeleteFunc(s.notices, func(p core.PendingNotice) bool { return p.Number == e.Queued && e.Queued != 0 })
	case core.MessageDropped:
		if e.Source == core.MessageSourceNotice {
			s.notices = slices.DeleteFunc(s.notices, func(p core.PendingNotice) bool { return p.MessageID == e.MessageID })
		}
	}
}

// foldLive applies a live Event to Runs, usage, notices or metadata. The Transcript has already put Messages in the Record.
// The caller holds the lock.
func (s *Record) foldLive(event core.Event) {
	switch e := event.(type) {
	case core.RunStarted:
		s.totals.runs = append(s.totals.runs, runStarted(e))
		s.totals.running = e.RunID
	case core.RunEnded:
		s.endRun(runEnded(e))
	case core.NoticeQueued, core.NoticeCommitted, core.MessageDropped:
		s.foldNotice(e)
	case core.MetadataChanged:
		s.applyMetadataLocked(e.Key, e.Value)
	}
}
