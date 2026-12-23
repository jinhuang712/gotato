package record

import (
	"cmp"
	"errors"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/models"
)

// rewind takes the Record back to point, and appends the session_rewound
// Checkpoint that holds it. entries are the Record's whole log. The Context and
// the notices that waited are as they were then; the metadata, the usage and
// the count of Runs stay as they are. A notice that waits now and is not among
// those of then is dropped with a message_dropped Event, and so is one whose
// kind is in drop.
//
// Nothing written before is rewritten, and it must not run while a Run is
// using the Record. When it returns an error, nothing changed.
func rewind(s *Record, entries []Entry, point hostlink.RewindPoint, drop []string) (core.SessionRewound, error) {
	kept, err := keptOf(entries, s.ID(), point)
	if err != nil {
		return core.SessionRewound{}, err
	}
	then, err := recordAt(entries, kept)
	if err != nil {
		return core.SessionRewound{}, err
	}
	notices := slices.DeleteFunc(then.notices, func(notice core.PendingNotice) bool { return slices.Contains(drop, notice.Kind) })
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, notice := range s.notices {
		if !slices.ContainsFunc(notices, func(kept core.PendingNotice) bool { return kept.MessageID == notice.MessageID }) {
			s.queue(core.MessageDropped{Header: s.header(), MessageID: notice.MessageID, Source: core.MessageSourceNotice, Why: core.DropWhyRewound})
		}
	}
	s.messages, s.segments.used, s.segments.positions, s.notices = then.messages, then.segments.used, then.segments.positions, notices
	s.totals.lastRunEnd, s.totals.ended, s.totals.endedReply = then.totals.lastRunEnd, then.totals.ended, then.totals.endedReply
	rewound := core.SessionRewound{Header: s.header(), Instance: s.log.claim.Instance, Epoch: s.log.claim.Epoch, Kept: kept}
	if point.After {
		rewound.After = models.MessageID(point.MessageID)
	} else {
		rewound.Before = models.MessageID(point.MessageID)
	}
	rewound = s.checkpoint().rewound(rewound)
	s.queue(rewound)
	return rewound, nil
}

// keptOf returns the number of the last Entry that a Rewind keeps.
func keptOf(entries []Entry, sessionID string, point hostlink.RewindPoint) (uint64, error) {
	id := models.MessageID(point.MessageID)
	if point.After {
		return runEndOf(entries, sessionID, id)
	}
	return runStartOf(entries, sessionID, id)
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
	return ok && dropped.Why == core.DropWhyRewound, err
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
	return 0, errorf(models.CodeInvalidArgument, "record: no Run of this Session was started by message %q", id)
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
		return nil, errEntriesRemoved()
	}
	var segments []Entry
	for _, entry := range entries[:start] {
		if entry.Kind == core.EventKindSegmentClosed {
			segments = append(segments, entry)
		}
	}
	return new(reader).read(entries[start:], segments)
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
		return nil, badEntry(entries[last], errors.New("not a session_rewound Event"))
	}
	earlier, err := historyAt(entries[:last], sessionID, rewound.Kept)
	if err != nil {
		return nil, err
	}
	return slices.Concat(earlier, entries[last+1:]), nil
}

// entriesTo returns the entries numbered at most at; entries are in Seq order.
func entriesTo(entries []Entry, at uint64) []Entry {
	end, found := slices.BinarySearchFunc(entries, at, func(entry Entry, seq uint64) int { return cmp.Compare(entry.Seq, seq) })
	if found {
		end++
	}
	return entries[:end]
}
