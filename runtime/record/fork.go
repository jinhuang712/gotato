package record

import (
	"maps"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// Results that Fork writes for the Tool calls of a Run that was going on in
// the parent when it was forked. The Record's own repair says the instance
// stopped, which is true only of a writer that is gone; the parent's writer
// may be alive and about to answer these calls.
const (
	forkedToolResult       = "This tool had not finished when the Session was forked. Whether it took effect is unknown."
	forkedNotRunToolResult = "This tool call had not started when the Session was forked."
)

// forkedRepairs returns messages with the results that repair added (their
// IDs start with "repair-") worded for a fork. The messages are copied.
func forkedRepairs(messages []models.Message) []models.Message {
	out := slices.Clone(messages)
	for i, message := range out {
		if message.Role != models.RoleToolResult || message.ToolResult == nil || !strings.HasPrefix(string(message.ID), "repair-") {
			continue
		}
		text := forkedNotRunToolResult
		if message.ToolResult.Executed {
			text = forkedToolResult
		}
		out[i] = repairResultWith(models.ToolCall{ID: message.ToolResult.CallID}, message.ToolResult.Executed, text)
	}
	return out
}

// forkedSpills returns messages with every spilled result that does not name a
// Record yet naming parentID: the body is an Entry of the parent's log, and
// the fork's own log does not hold it. The messages are copied when one
// changes.
func forkedSpills(messages []models.Message, parentID, parentEpoch string) []models.Message {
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
		spilled.SessionID = models.SessionID(parentID)
		spilled.RecordEpoch = parentEpoch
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
// the time of the fork.
func Fork(parent *Record, options ...Option) *Record {
	child := New(options...)
	parent.mu.RLock()
	defer parent.mu.RUnlock()
	child.parentID, child.parentSeq = parent.id, parent.log.head
	child.messages = forkedSpills(cloneMessages(parent.messages), parent.id, parent.epoch)
	if parent.totals.running != "" {
		child.messages = forkedRepairs(child.messages)
	}
	child.totals.usage = parent.totals.usage
	child.compactions = slices.Clone(parent.compactions)
	child.segments = parent.segments.inherited(parent.id, parent.epoch)
	if len(child.metadata) == 0 {
		child.metadata = maps.Clone(parent.metadata)
	}
	child.touch()
	return child
}

// inherited is what a fork takes of the Segments of the Record parentID: those
// of the Context, which keep their numbers and name the parent in their Source,
// unless they already name an earlier Record, and when the Messages were
// committed. An Entry number means something in the parent's log alone.
func (b *segmentBook) inherited(parentID, parentEpoch string) segmentBook {
	out := newSegmentBook()
	for _, segment := range b.list() {
		nameSource(&segment.Source, parentID, parentEpoch)
		for i := range segment.Merged {
			nameSource(&segment.Merged[i].Source, parentID, parentEpoch)
		}
		out.closed[segment.Number] = segment
	}
	out.used, out.max = slices.Clone(b.used), b.max
	for id, position := range b.positions {
		position.Number = 0
		out.positions[id] = position
	}
	return out
}

// nameSource names the Record a source is of, unless it names one.
func nameSource(source *core.SegmentSource, id, epoch string) {
	if source.SessionID == "" {
		source.SessionID, source.RecordEpoch = models.SessionID(id), epoch
	}
}
