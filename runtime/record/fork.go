package record

import (
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// spillsOf returns messages of the Record id with every spilled result that does
// not name a Record yet naming that one: the body is an Entry of its log, and
// the log of a Record that inherits the messages does not hold it. The messages
// are copied when one changes.
func spillsOf(messages []models.Message, id, epoch string) []models.Message {
	var out []models.Message
	for i, message := range messages {
		result := message.ToolResult
		if result == nil || result.Spilled == nil || result.Spilled.SessionID != "" {
			continue
		}
		if out == nil {
			out = slices.Clone(messages)
		}
		spilled := *result.Spilled
		spilled.SessionID = models.SessionID(id)
		spilled.RecordEpoch = epoch
		copied := *result
		copied.Spilled = &spilled
		out[i].ToolResult = &copied
	}
	if out == nil {
		return messages
	}
	return out
}

// Fork creates the Record of a new Session from parent, a Record read from the
// store. The fork has its own ID, records the parent ID and the point of the
// parent's log it branches at, copies Messages, Segments, Usage, Compactions
// and Metadata (unless options set the Metadata), and starts with empty Run and
// Event records. It is a state operation: no relationship between Sessions is
// implied.
//
// A parent with a Run in flight is copied as its log shows it. The Tool calls of
// that Run that have no result yet are answered in the fork as not finished at
// the time of the fork, and a reply that was streaming is kept as a Cut-off
// reply with the notice that tells the model of it.
func Fork(parent *Record, options ...Option) *Record {
	child := New(options...)
	parent.mu.RLock()
	defer parent.mu.RUnlock()
	child.parentID, child.parentSeq = parent.id, parent.log.head
	child.messages = spillsOf(cloneMessages(parent.messages), parent.id, parent.epoch)
	forked().reword(child.messages, parent.left.answers)
	for _, cut := range parent.left.cutOff {
		// No Entry of the fork holds the reply: its first one holds the Context whole.
		child.noteCutOff(cut, 0)
	}
	child.totals.usage = parent.totals.usage
	child.compactions = slices.Clone(parent.compactions)
	child.segments = parent.segments.inherited(parent.id, parent.epoch)
	child.startTail()
	if len(child.metadata) == 0 {
		child.metadata = maps.Clone(parent.metadata)
	}
	child.touch()
	return child
}

// inherited is what a fork takes of the Segments of the Record parentID: those
// of the Context, which keep their numbers and name the parent in their Source,
// unless they already name an earlier Record, and when the Messages were
// committed. Where they were means something in the parent's log alone: the
// fork holds them in its own first Entry (startTail).
func (b *segmentBook) inherited(parentID, parentEpoch string) segmentBook {
	out := newSegmentBook()
	for _, segment := range b.list() {
		nameSources(&segment, parentID, parentEpoch)
		out.closed[segment.Number] = segment
	}
	out.used, out.max, out.positions = slices.Clone(b.used), b.max, maps.Clone(b.positions)
	return out
}

// nameSources names the Record that each source of segment is of, unless it
// names one: the numbers of a source mean nothing in another Record's log.
func nameSources(segment *core.Segment, id, epoch string) {
	nameSource(&segment.Source, id, epoch)
	for i := range segment.Merged {
		nameSource(&segment.Merged[i].Source, id, epoch)
	}
}

// nameSource names the Record a source is of, unless it names one.
func nameSource(source *core.SegmentSource, id, epoch string) {
	if source.SessionID == "" {
		source.SessionID, source.RecordEpoch = models.SessionID(id), epoch
	}
}
