package record

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/models"
)

func init() {
	hostlink.EntriesBefore = entriesBefore
	hostlink.ViewRecord = view
	hostlink.Clone = clone
}

// entriesBefore returns the entries from before the Run that the user Message
// before started. entries are a Record's whole log.
func entriesBefore(entries []Entry, before models.MessageID) ([]Entry, error) {
	kept, err := runStartOf(entries, "", before)
	if err != nil {
		return nil, err
	}
	return entriesTo(entries, kept), nil
}

// clone returns a Record that was never stored, with the ID id, whose log
// starts with a copy of entries, the log of another Record from its first
// Entry on. Every Entry keeps its number, so what points into the log by
// position reads the copy, and the two Records share nothing. The notices that
// wait go with it, but those of the kinds in drop; a queued message does not.
func clone(entries []Entry, id string, drop []string) (*Record, error) {
	if last := len(entries) - 1; last < 0 || entries[last].Seq != uint64(len(entries)) {
		// [DATA-LOSS] a log with Entries removed, copied as it is, would pass for the whole history.
		return nil, models.ErrorOf(models.CodeInvalidState, "record: Entries of the Session were removed, so its history cannot be copied")
	}
	copied := make([]Entry, len(entries), len(entries)+1)
	for i, entry := range entries {
		data, err := dataIn(entry.Data, id)
		if err != nil {
			return nil, fmt.Errorf("record: entry %d (%s): %w", entry.Seq, entry.Kind, err)
		}
		entry.Data = data
		copied[i] = entry
	}
	var err error
	if copied[0], err = clonedCreation(entries, copied[0]); err != nil {
		return nil, err
	}
	s, err := rebuildRecord(copied, true, nil)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running != "" {
		// [DATA-LOSS] the Run may be going on elsewhere, so the copy can say neither that it ended nor what its tool calls did.
		return nil, models.ErrorOf(models.CodeBusy, "record: a Run of the Session has not ended")
	}
	s.copied, s.head = copied, 0
	s.dropQueued("forked")
	s.notices = slices.DeleteFunc(s.notices, func(n core.PendingNotice) bool {
		dropped := slices.Contains(drop, n.Kind)
		if dropped {
			s.emit(core.MessageDropped{Header: s.header(), MessageID: n.MessageID, Source: core.MessageSourceNotice, Why: "forked"})
		}
		return dropped
	})
	return s, nil
}

// copiedLog returns the Entries a clone copied, and the Event of the first of
// them, its session_created: the others happened in another Session, where they
// were published. Both are empty once the clone is written, and for any other
// Record. The caller holds the lock.
func (s *Record) copiedLog() ([]Entry, []core.Event, error) {
	if len(s.copied) == 0 {
		return nil, nil, nil
	}
	created, err := s.copied[0].Event(models.SessionID(s.id))
	if err != nil {
		return nil, nil, err
	}
	return s.copied, []core.Event{created}, nil
}

// dataIn returns the JSON of a stored Event with id as its Session, and every
// other field as it was written, also one this version does not know.
func dataIn(data json.RawMessage, id string) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	session, err := json.Marshal(id)
	if err != nil {
		return nil, err
	}
	fields["session_id"] = session
	return json.Marshal(fields)
}

// clonedCreation returns the first Entry of a clone of entries: created, the
// copy of their first one, with an epoch of its own, the time of the clone,
// and where the clone was forked.
func clonedCreation(entries []Entry, created Entry) (Entry, error) {
	event, err := created.Event("")
	if err != nil {
		return Entry{}, err
	}
	creation, ok := event.(core.SessionCreated)
	if !ok {
		return Entry{}, fmt.Errorf("record: entry %d does not hold a session_created Event", created.Seq)
	}
	parent, err := entries[0].Event("")
	if err != nil {
		return Entry{}, err
	}
	creation.CreatedAt = time.Now().UTC()
	creation.RecordEpoch = newEpoch()
	creation.ForkedFrom = &core.ForkedFrom{SessionID: parent.Head().SessionID, Number: entries[len(entries)-1].Seq}
	return entryOf(creation, created.Instance)
}
