package record

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// reader rebuilds a Record from its log. It holds what only the reading needs:
// what was in flight at the Entry it has come to, which is what a writer that
// stopped left unsettled once the log ends.
type reader struct {
	rec *Record
	// keepEvents says the Events read are kept in the Record's window.
	keepEvents bool
	// started are the Tool calls that started, each with the place of the reply
	// that made it, lastCalls, among the Messages read since the Checkpoint.
	started   map[startedCall]bool
	lastCalls int
	// streaming are the replies that were streaming.
	streaming []replyPart
	// queued are the user messages queued and neither committed nor dropped.
	queued []core.MessageQueued
}

// replyPart is the text a streaming reply had produced.
type replyPart struct {
	runID     models.RunID
	messageID models.MessageID
	text      string
}

// read rebuilds a Record from entries, a log in Seq order that starts at a
// Checkpoint: the facts a store loads, or the whole log. segments are the
// segment_closed Entries from before that Checkpoint, which it may list. The
// facts alone rebuild the whole Record; log Entries add only Events to its
// window. The Record has no journal: it is for reading until a writer takes it.
func (r *reader) read(entries, segments []Entry) (*Record, error) {
	if len(entries) == 0 || !entries[0].IsCheckpoint() {
		return nil, models.ErrorOf(models.CodeInvalidArgument, "record: a log must start at a checkpoint")
	}
	r.rec = blank()
	if err := r.applySegments(segments); err != nil {
		return nil, err
	}
	if err := r.applyLog(entries); err != nil {
		return nil, err
	}
	if r.rec.id == "" {
		return nil, models.ErrorOf(models.CodeInvalidArgument, "record: checkpoint has no id")
	}
	if err := r.finish(); err != nil {
		return nil, err
	}
	r.rec.log.head = entries[len(entries)-1].Seq
	r.rec.log.last = r.rec.log.head
	return r.rec, nil
}

// finish makes the Context whole once every Entry is read, and notes what the
// last writer left unsettled: it answers the Tool calls that have no result,
// ends the replies that were streaming, and puts the Segments in front.
func (r *reader) finish() error {
	left := unsettled{queued: r.queued}
	var last []models.Message
	r.rec.messages, last = repair(r.rec.messages, r.started)
	if len(last) > 0 && last[0].RunID != "" && last[0].RunID == r.rec.totals.running {
		left.answers = last
	}
	read := len(r.rec.messages)
	r.cutOffStreaming("")
	left.cutOff = slices.Clone(r.rec.messages[read:])
	r.rec.left = left
	return r.rec.putSegmentsInFront()
}

// applySegments folds the segment_closed Entries from before the Checkpoint.
func (r *reader) applySegments(segments []Entry) error {
	for _, entry := range segments {
		if entry.Kind != core.EventKindSegmentClosed {
			return models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: entry %d (%s) is not a segment_closed Entry", entry.Seq, entry.Kind))
		}
		if err := r.apply(entry); err != nil {
			return err
		}
	}
	return nil
}

// applyLog folds entries, in Seq order.
func (r *reader) applyLog(entries []Entry) error {
	for i, entry := range entries {
		// [DATA-LOSS] Entries out of order would rebuild a Session that never was.
		if i > 0 && entry.Seq <= entries[i-1].Seq {
			return models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: entry %d follows entry %d", entry.Seq, entries[i-1].Seq))
		}
		if err := r.apply(entry); err != nil {
			return err
		}
		r.rec.updatedAt = entry.At
	}
	return nil
}

// apply folds one Entry into the Record.
func (r *reader) apply(entry Entry) error {
	event, err := core.UnmarshalEvent(entry.Data)
	if err != nil {
		return models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: entry %d (%s): %v", entry.Seq, entry.Kind, err))
	}
	// [DATA-LOSS] a kind this version does not know may be a fact, and leaving it out would misread the Session.
	if _, unknown := event.(core.UnknownEvent); unknown {
		return models.ErrorOf(models.CodeNotSupported, fmt.Sprintf("record: entry %d has unknown kind %q", entry.Seq, entry.Kind))
	}
	event = withNumber(event, entry.Seq)
	r.fold(event)
	at := event.Head().Time
	if at.IsZero() {
		at = entry.At
	}
	r.rec.segments.indexMessage(event, at)
	if r.keepEvents {
		r.rec.window.retain(withoutBody(event))
	}
	return nil
}

// fold folds an Event into the Record and into what is in flight.
func (r *reader) fold(event core.Event) {
	if from, ok := checkpointOf(event); ok {
		r.restore(event, from)
		return
	}
	r.foldMessage(event)
	r.foldInFlight(event)
	r.rec.fold(event)
	r.foldLog(event)
}

// restore takes on the state of a Checkpoint, after which nothing from before
// it is in flight.
func (r *reader) restore(event core.Event, from checkpoint) {
	switch e := event.(type) {
	case core.SessionCreated:
		r.rec.id = string(e.SessionID)
		r.rec.createdAt = e.CreatedAt
		r.rec.epoch = e.RecordEpoch
		if e.ForkedFrom != nil {
			r.rec.parentID, r.rec.parentSeq = string(e.ForkedFrom.SessionID), e.ForkedFrom.Number
		}
	case core.CompactionEnded:
		r.resume(e.SessionID, Claim{Instance: e.Instance, Epoch: e.Epoch})
	case core.SessionRewound:
		r.resume(e.SessionID, Claim{Instance: e.Instance, Epoch: e.Epoch})
	}
	r.rec.restore(from)
	r.started, r.streaming = nil, nil
	r.lastCalls = lastToolCallIndex(r.rec.messages)
}

// resume starts at a Checkpoint in the middle of a log, which claim wrote: a
// load that starts there has not read session_created or the Claim.
func (r *reader) resume(id models.SessionID, claim Claim) {
	if r.rec.id == "" {
		r.rec.id = string(id)
	}
	if claim.Instance != "" {
		// The writer that holds the Session writes its Checkpoint, so the
		// Session is busy until a session_released after it says otherwise.
		r.rec.log.claim, r.rec.log.busy = claim, true
	}
}

// foldMessage adds the Message an Event commits. A reply that was streaming
// ends with the next Message, unless that is the reply itself.
func (r *reader) foldMessage(event core.Event) {
	message, ok := messageOf(event)
	if !ok {
		return
	}
	r.cutOffStreaming(message.ID)
	r.rec.messages = append(r.rec.messages, message)
	if _, reply := event.(core.ReplyEnded); reply && len(message.ToolCalls) > 0 {
		r.lastCalls = len(r.rec.messages) - 1
	}
}

// foldInFlight folds an Event that begins or ends something a writer can leave
// open: a message in the queue, a reply, a Tool call.
func (r *reader) foldInFlight(event core.Event) {
	switch e := event.(type) {
	case core.MessageQueued:
		r.queued = append(r.queued, e)
	case core.MessageCommitted:
		r.unqueue(e.Message.ID)
	case core.MessageDropped:
		r.unqueue(e.MessageID)
	case core.ReplyPartKept:
		r.addPart(replyPart{runID: e.RunID, messageID: e.MessageID, text: e.Text})
	case core.ToolStarted:
		if r.started == nil {
			r.started = map[startedCall]bool{}
		}
		r.started[startedCall{reply: r.lastCalls, call: e.CallID}] = true
	case core.RunEnded:
		// A reply of a Run that ended and left parts but no Message was
		// refused, by a limit for one: it is not part of the history.
		r.streaming = slices.DeleteFunc(r.streaming, func(part replyPart) bool { return part.runID == e.RunID })
	}
}

// foldLog folds an Event of the Record itself: a Segment, or who writes it.
func (r *reader) foldLog(event core.Event) {
	switch e := event.(type) {
	case core.SegmentClosed:
		r.rec.segments.add(e.Segment)
	case core.SessionClaimed:
		r.rec.log.claim, r.rec.log.busy = Claim{Instance: e.Instance, Epoch: e.Epoch}, true
	case core.SessionReleased:
		r.rec.log.busy = false
	}
}

func (r *reader) unqueue(id models.MessageID) {
	r.queued = slices.DeleteFunc(r.queued, func(queued core.MessageQueued) bool { return queued.MessageID == id })
}

// addPart collects a part of a reply that was streaming.
func (r *reader) addPart(part replyPart) {
	for i := range r.streaming {
		if r.streaming[i].messageID == part.messageID {
			r.streaming[i].text += part.text
			return
		}
	}
	r.streaming = append(r.streaming, part)
}

// cutOffStreaming ends the streaming replies whose Message never arrived, but
// the one with ID committed, as cut-off replies with the text they streamed.
func (r *reader) cutOffStreaming(committed models.MessageID) {
	for _, part := range r.streaming {
		if part.messageID == committed || part.text == "" {
			continue
		}
		r.rec.messages = append(r.rec.messages, models.Message{
			ID: part.messageID, RunID: part.runID, Role: models.RoleAssistant, StopReason: models.StopReasonCutOff,
			Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: part.text}},
		})
	}
	r.streaming = nil
}

// putSegmentsInFront puts the Messages that render the Segments a Checkpoint
// listed in front of those read since: a log can hold a Segment after the
// Checkpoint that uses it.
func (s *state) putSegmentsInFront() error {
	for _, number := range s.segments.used {
		// [DATA-LOSS] a Context without one of its Segments would pass for the whole.
		if _, ok := s.segments.closed[number]; !ok {
			return models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: the checkpoint uses segment %d, which the log does not hold", number))
		}
	}
	if len(s.segments.used) > 0 {
		s.messages = append(s.segments.rendered(), s.messages...)
	}
	return nil
}

// view rebuilds a Record from its whole log, for reading only: its facts, every
// Run record, and its Events.
func view(entries []Entry) (*Record, error) {
	return (&reader{keepEvents: true}).read(entries, nil)
}

// fromLoaded rebuilds a Record from one load of it: its facts from the last
// Checkpoint on, which hold the Runs, the usage, the notices and the Claim as
// well as the Messages. It all comes from the one read, so there is nothing for
// it to disagree with.
func fromLoaded(loaded Loaded) (*Record, error) {
	rec, err := new(reader).read(loaded.Entries, loaded.Segments)
	if err != nil {
		return nil, err
	}
	rec.log.head, rec.log.last = loaded.Seq, loaded.Seq
	// A load that starts at a later Checkpoint has not read session_created:
	// what it held comes from the Header.
	header := loaded.Header
	rec.epoch, rec.parentID = cmp.Or(rec.epoch, header.Epoch), cmp.Or(rec.parentID, header.Info.ParentID)
	if rec.createdAt.IsZero() {
		rec.createdAt = header.Info.CreatedAt
	}
	if last := header.Info.LastRun; last != nil && last.EndedAt.Equal(rec.totals.lastRunEnd) {
		rec.totals.ended, rec.totals.endedReply = *last, header.Info.LastReply
	}
	return rec, nil
}
