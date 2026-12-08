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
	hostlink.Rewind = func(s *Record, entries []Entry, before models.MessageID, drop []string) (core.SessionRewound, error) {
		return s.rewind(entries, before, drop)
	}
}

// rewind takes the Record back to where it stood before the Run that the user
// Message before started, and appends the session_rewound Checkpoint that
// holds it. entries are the Record's whole log. The Context, the loaded Tools
// and the notices that waited are as they were then; the metadata, the usage
// and the count of Runs stay as they are. A notice that waits now and is not
// among those of then is dropped with a message_dropped Event, and so is one
// whose kind is in drop.
//
// Nothing written before is rewritten, and it must not run while a Run is
// using the Record. When it returns an error, nothing changed.
func (s *Record) rewind(entries []Entry, before models.MessageID, drop []string) (core.SessionRewound, error) {
	kept, err := runStartOf(entries, s.ID(), before)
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
			s.emit(core.MessageDropped{Header: s.header(), MessageID: notice.MessageID, Source: core.MessageSourceNotice, Why: "rewound"})
		}
	}
	s.messages, s.used, s.positions = then.messages, then.used, then.positions
	s.loaded, s.notices, s.lastRunEnd = then.loaded, notices, then.lastRunEnd
	tail := cloneMessages(s.messages[min(s.prefixLen(), len(s.messages)):])
	s.touch()
	rewound := core.SessionRewound{
		Header: s.header(), Instance: s.claim.Instance, Epoch: s.claim.Epoch, Before: before, Kept: kept,
		Messages: tail, Segments: slices.Clone(s.used), Tail: tailPositions(tail, s.positions),
		LoadedTools: slices.Clone(s.loaded), Notices: slices.Clone(s.notices), LastRunEnd: s.lastRunEnd,
		Metadata: maps.Clone(s.metadata), History: slices.Clone(s.compactions),
		Runs: s.baseRuns + len(s.runs), Usage: s.usage,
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
	s.restore(checkpointState{messages: e.Messages, metadata: e.Metadata, compactions: e.History, loaded: e.LoadedTools, segments: e.Segments, tail: e.Tail})
	s.restoreTotals(e.Runs, e.Usage, e.LastRunEnd)
	s.notices = slices.Clone(e.Notices)
	if e.Instance != "" {
		// The writer that holds the Session writes its Checkpoint, so the
		// Session is busy until a session_released after it says otherwise.
		s.claim = Claim{Instance: e.Instance, Epoch: e.Epoch}
		s.busy = true
	}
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
