package record

import (
	"maps"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// state is what a Session holds: everything a Checkpoint keeps, and nothing
// about who writes it or where to. It has no lock: the Record that holds it
// has one. A new field belongs in checkpoint too, or a load forgets it.
type state struct {
	// messages are the Context's Messages: those that render the Segments it
	// starts with, and then the tail.
	messages    []models.Message
	segments    segmentBook
	compactions []core.Compaction
	// metadata is never nil (setMetadata).
	metadata map[string]string
	// notices are the notices queued and neither committed nor dropped.
	notices []core.PendingNotice
	// queued are the user messages queued and neither committed nor dropped.
	queued []core.PendingMessage
	totals runTotals
}

// checkpoint is a state as a Checkpoint Event holds it: with the tail alone,
// and the Segments by their numbers, since each is stored once in an Entry of
// its own.
type checkpoint struct {
	tail        []models.Message
	positions   []core.MessagePosition
	segments    []int
	compactions []core.Compaction
	metadata    map[string]string
	notices     []core.PendingNotice
	queued      []core.PendingMessage
	runs        int
	usage       models.Usage
	lastRunEnd  time.Time
	running     models.RunID
}

// checkpoint copies the state for an Event.
func (s *state) checkpoint() checkpoint {
	tail := s.tail()
	return checkpoint{
		tail:        tail,
		positions:   tailPositions(tail, s.segments.positions),
		segments:    slices.Clone(s.segments.used),
		compactions: slices.Clone(s.compactions),
		metadata:    maps.Clone(s.metadata),
		notices:     slices.Clone(s.notices),
		queued:      slices.Clone(s.queued),
		runs:        s.totals.count(),
		usage:       s.totals.usage,
		lastRunEnd:  s.totals.lastRunEnd,
		running:     s.totals.running,
	}
}

// restore takes on the state a Checkpoint holds. The Messages of its Segments
// come in front once the log has been read (putSegmentsInFront). The Runs it
// counts that have not been read are counted in baseRuns: all of them for a
// load that starts at the Checkpoint, none when the whole log is read.
func (s *state) restore(from checkpoint) {
	s.messages = from.tail
	s.segments.used = slices.Clone(from.segments)
	s.segments.keepPositions(from.positions)
	s.compactions = from.compactions
	s.setMetadata(from.metadata)
	s.keepNotices(from.notices)
	s.keepQueued(from.queued)
	s.totals.baseRuns = from.runs - len(s.totals.runs)
	s.totals.usage = from.usage
	s.totals.lastRunEnd = from.lastRunEnd.UTC()
	s.totals.running = from.running
}

// checkpointOf reads a Checkpoint Event; ok is false for any other Event.
func checkpointOf(event core.Event) (from checkpoint, ok bool) {
	switch e := event.(type) {
	case core.SessionCreated:
		return checkpoint{
			tail: e.Messages, positions: e.Tail, segments: e.Segments, compactions: e.Compactions, metadata: e.Metadata,
			runs: e.Runs, usage: e.Usage, lastRunEnd: e.LastRunEnd,
		}, true
	case core.CompactionEnded:
		return checkpoint{
			tail: e.Messages, positions: e.Tail, segments: e.Segments, compactions: e.History, metadata: e.Metadata, notices: e.Notices,
			queued: e.Queued, runs: e.Runs, usage: e.Usage, lastRunEnd: e.LastRunEnd, running: e.Running,
		}, true
	case core.SessionRewound:
		return checkpoint{
			tail: e.Messages, positions: e.Tail, segments: e.Segments, compactions: e.History, metadata: e.Metadata, notices: e.Notices,
			queued: e.Queued, runs: e.Runs, usage: e.Usage, lastRunEnd: e.LastRunEnd,
		}, true
	}
	return checkpoint{}, false
}

// created is e, the first Entry of a Record, with the state c. No Run goes and
// nothing waits then, so the Event has no field for either: startLog queues the
// notices that wait after it, and forgets the messages.
func (c checkpoint) created(e core.SessionCreated) core.SessionCreated {
	e.Messages, e.Tail, e.Segments, e.Compactions, e.Metadata = c.tail, c.positions, c.segments, c.compactions, c.metadata
	e.Runs, e.Usage, e.LastRunEnd = c.runs, c.usage, c.lastRunEnd
	return e
}

// compacted is e, the end of a compaction, with the state c.
func (c checkpoint) compacted(e core.CompactionEnded) core.CompactionEnded {
	e.Messages, e.Tail, e.Segments, e.History, e.Metadata, e.Notices = c.tail, c.positions, c.segments, c.compactions, c.metadata, c.notices
	e.Queued, e.Runs, e.Usage, e.LastRunEnd, e.Running = c.queued, c.runs, c.usage, c.lastRunEnd, c.running
	return e
}

// rewound is e, a Session that went back, with the state c. It goes back
// between two Runs, so the Event has no field for one that goes.
func (c checkpoint) rewound(e core.SessionRewound) core.SessionRewound {
	e.Messages, e.Tail, e.Segments, e.History, e.Metadata, e.Notices = c.tail, c.positions, c.segments, c.compactions, c.metadata, c.notices
	e.Queued, e.Runs, e.Usage, e.LastRunEnd = c.queued, c.runs, c.usage, c.lastRunEnd
	return e
}

// fold applies an Event about a Run, a queue or the metadata. A live Session
// has put its Messages in the state before it writes their Events, so the
// Messages are folded by the reader of a log alone.
func (s *state) fold(event core.Event) {
	switch e := event.(type) {
	case core.RunStarted:
		s.totals.runs = append(s.totals.runs, runStarted(e))
		s.totals.running = e.RunID
	case core.RunEnded:
		s.endRun(runEnded(e))
	case core.NoticeQueued:
		s.queueNotice(e)
	case core.NoticeCommitted:
		s.notices = slices.DeleteFunc(s.notices, func(p core.PendingNotice) bool { return e.Queued != 0 && p.Number == e.Queued })
	case core.MessageQueued:
		s.queued = append(s.queued, core.PendingMessage{MessageID: e.Message.ID, Source: e.Source, RunID: e.RunID})
	case core.MessageCommitted:
		s.unqueue(e.Message.ID)
	case core.MessageDropped:
		if e.Source == core.MessageSourceNotice {
			s.notices = slices.DeleteFunc(s.notices, func(p core.PendingNotice) bool { return p.Message.ID == e.MessageID })
		} else {
			s.unqueue(e.MessageID)
		}
	case core.MetadataChanged:
		s.set(e.Key, e.Value)
	}
}

// queueNotice keeps a service's notice until it is committed or dropped.
// Gotato's own, such as time_away, is worked out afresh at each Run start, so
// keeping one would only risk a stale or a duplicate.
func (s *state) queueNotice(e core.NoticeQueued) {
	if fromService(e.Message) {
		s.notices = append(s.notices, core.PendingNotice{Message: e.Message, Number: e.Number})
	}
}

// keepNotices takes on copies of those of notices that a service sent.
func (s *state) keepNotices(notices []core.PendingNotice) {
	s.notices = slices.DeleteFunc(cloneNotices(notices), func(p core.PendingNotice) bool { return !fromService(p.Message) })
}

// unqueue forgets a user message that waits no more.
func (s *state) unqueue(id models.MessageID) {
	s.queued = slices.DeleteFunc(s.queued, func(p core.PendingMessage) bool { return p.MessageID == id })
}

// keepQueued adds the messages that waited at a Checkpoint to those read before
// it.
func (s *state) keepQueued(queued []core.PendingMessage) {
	read := s.queued
	for _, message := range queued {
		// [CONTRACT] a whole log holds the message_queued of each too, and one message is dropped once.
		if !slices.ContainsFunc(read, func(p core.PendingMessage) bool { return p.MessageID == message.MessageID }) {
			s.queued = append(s.queued, message)
		}
	}
}

// fromService reports whether message is a notice of a service. A notice that
// an earlier version stored has no Message, so it waits no more.
func fromService(message models.Message) bool {
	return message.Notice != nil && message.Notice.Source == models.NoticeSourceService
}

// tail copies the Messages after the Segments.
func (s *state) tail() []models.Message {
	return cloneMessages(s.messages[s.segments.prefixLen():])
}

// setMetadata takes on metadata, which may be nil.
func (s *state) setMetadata(metadata map[string]string) {
	if metadata == nil {
		metadata = map[string]string{}
	}
	s.metadata = metadata
}

// holds reports whether setting key to value, where an empty value deletes it,
// would change nothing.
func (s *state) holds(key, value string) bool {
	current, ok := s.metadata[key]
	return current == value && (ok || value == "")
}

// set sets key, or deletes it when value is empty.
func (s *state) set(key, value string) {
	if value == "" {
		delete(s.metadata, key)
	} else {
		s.metadata[key] = value
	}
}

// replaceContext makes the Context the Segments of numbers, which are closed,
// followed by tail, and forgets the positions of the Messages that left it.
func (s *state) replaceContext(numbers []int, tail []models.Message) {
	s.segments.used = slices.Clone(numbers)
	s.messages = append(s.segments.rendered(), cloneMessages(tail)...)
	s.segments.keepPositions(tailPositions(tail, s.segments.positions))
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

func cloneMessages(messages []models.Message) []models.Message {
	out := make([]models.Message, len(messages))
	for i, message := range messages {
		out[i] = message.Clone()
	}
	return out
}

func cloneNotices(notices []core.PendingNotice) []core.PendingNotice {
	out := slices.Clone(notices)
	for i := range out {
		out[i].Message = out[i].Message.Clone()
	}
	return out
}
