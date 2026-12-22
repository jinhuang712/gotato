package record

import (
	"fmt"
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/models"
)

func init() {
	hostlink.Rewind = func(s *Record, entries []Entry, before, after models.MessageID, drop []string) (core.SessionRewound, error) {
		return s.rewind(entries, before, after, drop)
	}
}

// whyRewound is the why of a notice that a Rewind drops.
const whyRewound = "rewound"

// rewind takes the Record back to where it stood before the Run that the user
// Message before started, or after the one that after started, and appends
// the session_rewound Checkpoint that holds it. entries are the Record's whole
// log. The Context and the notices that waited are as they were then; the metadata, the usage and the count of Runs stay as they are. A
// notice that waits now and is not among those of then is dropped with a
// message_dropped Event, and so is one whose kind is in drop.
//
// Nothing written before is rewritten, and it must not run while a Run is
// using the Record. When it returns an error, nothing changed.
func (s *Record) rewind(entries []Entry, before, after models.MessageID, drop []string) (core.SessionRewound, error) {
	kept, err := keptOf(entries, s.ID(), before, after)
	if err != nil {
		return core.SessionRewound{}, err
	}
	then, err := recordAt(entries, kept)
	if err != nil {
		return core.SessionRewound{}, err
	}
	notices := slices.DeleteFunc(then.notices, func(n core.PendingNotice) bool { return slices.Contains(drop, n.Kind) })
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, notice := range s.notices {
		if !slices.ContainsFunc(notices, func(n core.PendingNotice) bool { return n.MessageID == notice.MessageID }) {
			s.emit(core.MessageDropped{Header: s.header(), MessageID: notice.MessageID, Source: core.MessageSourceNotice, Why: whyRewound})
		}
	}
	s.messages, s.segments.used, s.segments.positions = then.messages, then.segments.used, then.segments.positions
	s.notices, s.totals.lastRunEnd = notices, then.totals.lastRunEnd
	s.totals.ended, s.totals.endedReply = then.totals.ended, then.totals.endedReply
	tail := cloneMessages(s.messages[min(s.segments.prefixLen(), len(s.messages)):])
	s.touch()
	rewound := core.SessionRewound{
		Header: s.header(), Instance: s.log.claim.Instance, Epoch: s.log.claim.Epoch, Before: before, After: after, Kept: kept,
		Messages: tail, Segments: slices.Clone(s.segments.used), Tail: tailPositions(tail, s.segments.positions),
		Notices: slices.Clone(s.notices), LastRunEnd: s.totals.lastRunEnd,
		Metadata: maps.Clone(s.metadata), History: slices.Clone(s.compactions),
		Runs: s.totals.count(), Usage: s.totals.usage,
	}
	s.emit(rewound)
	return rewound, nil
}

// foldRewound folds a session_rewound Checkpoint into the Record's state. The
// caller has the Record to itself.
func (s *Record) foldRewound(e core.SessionRewound) {
	if s.id == "" {
		// A load that starts at this Checkpoint has not read session_created.
		s.id = string(e.SessionID)
	}
	s.restore(checkpointState{messages: e.Messages, metadata: e.Metadata, compactions: e.History, segments: e.Segments, tail: e.Tail})
	s.restoreTotals(e.Runs, e.Usage, e.LastRunEnd)
	s.notices = slices.Clone(e.Notices)
	if e.Instance != "" {
		// The writer that holds the Session writes its Checkpoint, so the
		// Session is busy until a session_released after it says otherwise.
		s.log.claim = Claim{Instance: e.Instance, Epoch: e.Epoch}
		s.log.busy = true
	}
}

// keptOf returns the number of the last Entry that a Rewind keeps.
func keptOf(entries []Entry, sessionID string, before, after models.MessageID) (uint64, error) {
	switch {
	case before != "" && after != "":
		return 0, models.ErrorOf(models.CodeInvalidArgument, "record: a Session goes back to before a message or after one, not both")
	case after != "":
		return runEndOf(entries, sessionID, after)
	}
	return runStartOf(entries, sessionID, before)
}

// runEndOf returns the number of the last Entry that goes on from the Run the
// user Message id started: the one before the next Run, or before the Session
// went back. A compaction since the Run, and the notices that waited then, are
// part of it.
func runEndOf(entries []Entry, sessionID string, id models.MessageID) (uint64, error) {
	before, err := runStartOf(entries, sessionID, id)
	if err != nil {
		return 0, err
	}
	end := before + 1
	for _, entry := range entries {
		if entry.Seq <= end {
			continue
		}
		if over, err := endsPart(entry, sessionID); over || err != nil {
			return end, err
		}
		end = entry.Seq
	}
	return end, nil
}

// endsPart reports whether an Entry ends the part of the log that goes on from
// one Run: another Run starts, or the Session goes back, which drops the
// notices that waited right before its session_rewound.
func endsPart(entry Entry, sessionID string) (bool, error) {
	if entry.Kind != core.EventKindMessageDropped {
		return entry.Kind == core.EventKindRunStarted || entry.Kind == core.EventKindSessionRewound, nil
	}
	event, err := entry.Event(models.SessionID(sessionID))
	dropped, ok := event.(core.MessageDropped)
	return ok && dropped.Why == whyRewound, err
}

// runStartOf returns the number of the last Entry before the Run that the user
// Message id started. A message a Run took while it went is refused: the
// Context before it ends in the middle of that Run's work.
func runStartOf(entries []Entry, sessionID string, id models.MessageID) (uint64, error) {
	var start uint64
	first := false
	for _, entry := range entries {
		switch entry.Kind {
		case core.EventKindRunStarted:
			start, first = entry.Seq, true
		case core.EventKindMessageCommitted:
			event, err := entry.Event(models.SessionID(sessionID))
			if err != nil {
				return 0, err
			}
			if message, ok := messageOf(event); ok && message.ID == id && first {
				return start - 1, nil
			}
			first = false
		}
	}
	return 0, models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: no Run of this Session was started by message %q", id))
}

// recordAt rebuilds the Record as it stood at Entry at, from the last
// Checkpoint up to it.
func recordAt(entries []Entry, at uint64) (*Record, error) {
	entries = entriesTo(entries, at)
	start := len(entries) - 1
	for start >= 0 && !entries[start].IsCheckpoint() {
		start--
	}
	if start < 0 {
		// [DATA-LOSS] a log pruned past this point cannot say what the Context was, and a guess would pass for it.
		return nil, models.ErrorOf(models.CodeInvalidState, "record: the Entries that hold this part of the Session were removed")
	}
	var segments []Entry
	for _, entry := range entries[:start] {
		if entry.Kind == core.EventKindSegmentClosed {
			segments = append(segments, entry)
		}
	}
	return rebuildRecord(entries[start:], false, segments)
}

// historyAt returns the entries that are part of the history as it stood at
// Entry at: those up to it, without what a session_rewound among them left
// behind. A session_rewound that was itself left behind says nothing.
func historyAt(entries []Entry, sessionID string, at uint64) ([]Entry, error) {
	entries = entriesTo(entries, at)
	last := len(entries) - 1
	for last >= 0 && entries[last].Kind != core.EventKindSessionRewound {
		last--
	}
	if last < 0 {
		return entries, nil
	}
	event, err := entries[last].Event(models.SessionID(sessionID))
	if err != nil {
		return nil, err
	}
	rewound, ok := event.(core.SessionRewound)
	if !ok {
		return nil, fmt.Errorf("record: entry %d of %s does not hold a session_rewound Event", entries[last].Seq, sessionID)
	}
	earlier, err := historyAt(entries[:last], sessionID, rewound.Kept)
	if err != nil {
		return nil, err
	}
	return slices.Concat(earlier, entries[last+1:]), nil
}

// entriesTo returns the entries numbered at most at.
func entriesTo(entries []Entry, at uint64) []Entry {
	if end := slices.IndexFunc(entries, func(e Entry) bool { return e.Seq > at }); end >= 0 {
		return entries[:end]
	}
	return entries
}
