package record

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// entriesBefore returns the entries from before the Run that the user Message
// before started. entries are a Record's whole log.
func entriesBefore(entries []Entry, before models.MessageID) ([]Entry, error) {
	kept, err := runStartOf(entries, "", before)
	if err != nil {
		return nil, err
	}
	return entriesTo(entries, kept), nil
}

// entriesAt returns the entries up to and including Entry at, and the rest of
// the step that wrote it (stepEnd).
func entriesAt(entries []Entry, at uint64) ([]Entry, error) {
	var head uint64
	if len(entries) > 0 {
		head = entries[len(entries)-1].Seq
	}
	if at > head {
		return nil, errorf(models.CodeInvalidArgument, "record: Entry %d is past the Session's head %d", at, head)
	}
	if len(entries) == 0 || at < entries[0].Seq {
		// [DATA-LOSS] a log pruned past this point cannot say what the Session held then.
		return nil, errEntriesRemoved()
	}
	end, err := stepEnd(entries, len(entriesTo(entries, at)))
	if err != nil {
		return nil, err
	}
	return entries[:end], nil
}

// stepEnd returns where the step that wrote entries[cut-1] ends, at cut or past
// it. A Record writes some Entries together, and a cut between them would keep
// a Session that never was: session_created with the Segments it lists, a
// closed Segment with the compaction_ended that uses it, and a Cut-off reply
// with the notice that tells the Model of it.
func stepEnd(entries []Entry, cut int) (int, error) {
	last, rest := entries[cut-1], entries[cut:]
	switch last.Kind {
	case core.EventKindSessionCreated, core.EventKindSegmentClosed:
		return cut + segmentsLeft(rest), nil
	case core.EventKindReplyCutOff:
		if len(rest) == 0 {
			return cut, nil
		}
		event, err := rest[0].Event("")
		if err != nil {
			return 0, err
		}
		if tellsOfCutOff(event, last.Seq) {
			return cut + 1, nil
		}
	}
	return cut, nil
}

// segmentsLeft is how many of entries go on with a step that closes Segments:
// more Segments, and the compaction_ended that uses them.
func segmentsLeft(entries []Entry) int {
	n := slices.IndexFunc(entries, func(entry Entry) bool { return entry.Kind != core.EventKindSegmentClosed })
	if n < 0 {
		return len(entries)
	}
	if entries[n].Kind == core.EventKindCompactionEnded {
		n++
	}
	return n
}

// tellsOfCutOff reports whether event commits the notice that the reply of
// Entry reply was cut off.
func tellsOfCutOff(event core.Event, reply uint64) bool {
	committed, ok := event.(core.NoticeCommitted)
	if !ok || committed.Message.Notice == nil {
		return false
	}
	notice := committed.Message.Notice
	return notice.Kind == core.NoticeReplyCutOff && notice.CausedBy == reply
}

// clone returns a Record that was never stored, with the ID id, whose log
// starts with a copy of entries, the log of another Record from its first
// Entry on. Every Entry keeps its number, so what points into the log by
// position reads the copy, and the two Records share nothing. The notices that
// wait go with it, but those of the kinds in drop; a queued message does not.
// An open Run at the end of entries is refused with busy.
func clone(entries []Entry, id string, drop []string) (*Record, error) {
	s, err := prepareClone(entries, id)
	if err != nil {
		return nil, err
	}
	if s.totals.running != "" {
		// [DATA-LOSS] the Run may be going on elsewhere, so the copy can say neither that it ended nor what its tool calls did.
		return nil, models.ErrorOf(models.CodeBusy, "record: a Run of the Session has not ended")
	}
	s.settleClone(drop)
	return s, nil
}

// cloneAt is clone for an explicit Entry cut point: when entries end in the
// middle of a Run, the copied Run is settled honestly as interrupted (with any
// streaming reply kept as a Cut-off reply) so the fork starts idle.
func cloneAt(entries []Entry, id string, drop []string) (*Record, error) {
	s, err := prepareClone(entries, id)
	if err != nil {
		return nil, err
	}
	s.settleClone(drop)
	return s, nil
}

func prepareClone(entries []Entry, id string) (*Record, error) {
	if last := len(entries) - 1; last < 0 || entries[last].Seq != uint64(len(entries)) {
		// [DATA-LOSS] a log with Entries removed, copied as it is, would pass for the whole history.
		return nil, models.ErrorOf(models.CodeInvalidState, "record: Entries of the Session were removed, so its history cannot be copied")
	}
	copied := make([]Entry, len(entries), len(entries)+1)
	for i, entry := range entries {
		data, err := dataIn(entry.Data, id)
		if err != nil {
			return nil, badEntry(entry, err)
		}
		entry.Data = data
		copied[i] = entry
	}
	var err error
	if copied[0], err = clonedCreation(entries, copied[0]); err != nil {
		return nil, err
	}
	s, err := view(copied)
	if err != nil {
		return nil, err
	}
	s.journal = &journal{copied: copied}
	s.log.head = 0
	return s, nil
}

// settleClone settles what was open where the clone was cut, and drops the
// waiting notices of the kinds in drop.
func (s *Record) settleClone(drop []string) {
	how := forked()
	s.settle(how)
	for _, notice := range slices.Clone(s.notices) {
		if slices.Contains(drop, notice.Kind) {
			s.commit(core.MessageDropped{Header: s.header(), MessageID: notice.MessageID, Source: core.MessageSourceNotice, Why: how.why})
		}
	}
}

// dataIn returns the JSON of a stored Event with id as its Session, and every
// other field as it was written, also one this version does not know.
func dataIn(data json.RawMessage, id string) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		// [DATA-LOSS] a null in a damaged log is no Event, and a copy of it would be one with an ID alone.
		return nil, errors.New("not a JSON object")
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
		return Entry{}, badEntry(created, errors.New("not a session_created Event"))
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
