package record

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/models"
)

func init() {
	hostlink.EntriesBefore = entriesBefore
	hostlink.EntriesAt = entriesAt
	hostlink.ViewRecord = view
	hostlink.Clone = clone
	hostlink.CloneAt = cloneAt
	hostlink.OpenRun = func(s *Record) models.RunID { return s.runningID() }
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

// entriesAt returns the entries up to and including Entry at, extending past
// atomic companion Entries (inherited Segments of session_created, ToolLoaded
// after ToolResultCommitted, and the reply_cut_off notice after ReplyCutOff).
func entriesAt(entries []Entry, at uint64) ([]Entry, error) {
	if len(entries) == 0 {
		return nil, models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: Entry %d is past the Session's head 0", at))
	}
	if head := entries[len(entries)-1].Seq; at > head {
		return nil, models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("record: Entry %d is past the Session's head %d", at, head))
	}
	if at < entries[0].Seq {
		// [DATA-LOSS] a log pruned past this point cannot say what the Session held then.
		return nil, models.ErrorOf(models.CodeInvalidState, "record: the Entries that hold this part of the Session were removed")
	}
	cut := includeCompanions(entries, len(entriesTo(entries, at)))
	return entries[:cut], nil
}

// includeCompanions advances cut past Entries written atomically with
// entries[cut-1] so cutting there keeps checkpoint Segments, loaded Tools, and
// Cut-off notices intact.
func includeCompanions(entries []Entry, cut int) int {
	if cut <= 0 || cut >= len(entries) {
		return cut
	}
	last := entries[cut-1]
	switch last.Kind {
	case core.EventKindSessionCreated, core.EventKindSegmentClosed:
		return advanceKinds(entries, cut, core.EventKindSegmentClosed)
	case core.EventKindToolResultCommitted:
		return advanceKinds(entries, cut, core.EventKindToolLoaded)
	case core.EventKindReplyCutOff:
		if isCutOffNoticeEntry(entries[cut], last.Seq) {
			return cut + 1
		}
	}
	return cut
}

func advanceKinds(entries []Entry, cut int, kind core.EventKind) int {
	for cut < len(entries) && entries[cut].Kind == kind {
		cut++
	}
	return cut
}

func isCutOffNoticeEntry(entry Entry, replySeq uint64) bool {
	if entry.Kind != core.EventKindNoticeCommitted {
		return false
	}
	ev, err := entry.Event("")
	if err != nil {
		return false
	}
	nc, ok := ev.(core.NoticeCommitted)
	return ok && nc.Message.Notice != nil && nc.Message.Notice.Kind == core.NoticeReplyCutOff && nc.Message.Notice.CausedBy == replySeq
}

// clone returns a Record that was never stored, with the ID id, whose log
// starts with a copy of entries, the log of another Record from its first
// Entry on. Every Entry keeps its number, so what points into the log by
// position reads the copy, and the two Records share nothing. The notices that
// wait go with it, but those of the kinds in drop; a queued message does not.
// An open Run at the end of entries is refused with busy.
func clone(entries []Entry, id string, drop []string) (*Record, error) {
	s, copied, err := prepareClone(entries, id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running != "" {
		// [DATA-LOSS] the Run may be going on elsewhere, so the copy can say neither that it ended nor what its tool calls did.
		return nil, models.ErrorOf(models.CodeBusy, "record: a Run of the Session has not ended")
	}
	s.finishCloneLocked(copied, drop)
	return s, nil
}

// cloneAt is clone for an explicit Entry cut point: when entries end in the
// middle of a Run, the copied Run is settled honestly as interrupted (with any
// streaming reply kept as a Cut-off reply) so the fork starts idle.
func cloneAt(entries []Entry, id string, drop []string) (*Record, error) {
	s, copied, err := prepareClone(entries, id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.finishCloneLocked(copied, drop)
	return s, nil
}

func prepareClone(entries []Entry, id string) (*Record, []Entry, error) {
	if last := len(entries) - 1; last < 0 || entries[last].Seq != uint64(len(entries)) {
		// [DATA-LOSS] a log with Entries removed, copied as it is, would pass for the whole history.
		return nil, nil, models.ErrorOf(models.CodeInvalidState, "record: Entries of the Session were removed, so its history cannot be copied")
	}
	copied := make([]Entry, len(entries), len(entries)+1)
	for i, entry := range entries {
		data, err := dataIn(entry.Data, id)
		if err != nil {
			return nil, nil, fmt.Errorf("record: entry %d (%s): %w", entry.Seq, entry.Kind, err)
		}
		entry.Data = data
		copied[i] = entry
	}
	var err error
	if copied[0], err = clonedCreation(entries, copied[0]); err != nil {
		return nil, nil, err
	}
	s, err := rebuildRecord(copied, true, nil)
	if err != nil {
		return nil, nil, err
	}
	return s, copied, nil
}

func (s *Record) finishCloneLocked(copied []Entry, drop []string) {
	s.copied, s.head = copied, 0
	s.dropQueued("forked")
	if s.running != "" {
		// [DATA-LOSS] a streaming reply cut by a mid-Run fork is stored as a Cut-off reply with its notice so later loads and models read it consistently.
		for _, message := range s.cutOff {
			s.tellCutOff(message)
		}
		s.cutOff = nil
		s.commitForkedRepairsLocked(s.running)
		s.interruptRunLocked(s.running)
	}
	s.notices = slices.DeleteFunc(s.notices, func(n core.PendingNotice) bool {
		dropped := slices.Contains(drop, n.Kind)
		if dropped {
			s.emit(core.MessageDropped{Header: s.header(), MessageID: n.MessageID, Source: core.MessageSourceNotice, Why: "forked"})
		}
		return dropped
	})
}

// commitForkedRepairsLocked turns the in-memory repaired results of an open Run
// cut by a fork into durable ToolResultCommitted entries with fork-specific
// wording, so reloads preserve the exact prefix even if CallIDs repeat later.
func (s *Record) commitForkedRepairsLocked(runID models.RunID) {
	inRun := false
	for i, m := range s.messages {
		if m.Role == models.RoleAssistant {
			inRun = m.RunID == runID
			continue
		}
		if m.Role != models.RoleToolResult {
			inRun = false
			continue
		}
		if !inRun || m.ToolResult == nil || !strings.HasPrefix(string(m.ID), "repair-") {
			continue
		}
		repaired := forkedRepairMessage(m, runID)
		s.messages[i] = repaired
		hdr := s.header()
		hdr.RunID = runID
		s.emit(core.ToolResultCommitted{Header: hdr, Message: repaired.Clone(), CallID: repaired.ToolResult.CallID, Status: repaired.ToolResult.Status})
	}
}

func forkedRepairMessage(m models.Message, runID models.RunID) models.Message {
	text := forkedNotRunToolResult
	if m.ToolResult.Executed {
		text = forkedToolResult
	}
	repaired := repairResultWith(models.ToolCall{ID: m.ToolResult.CallID}, m.ToolResult.Executed, text)
	repaired.RunID = runID
	return repaired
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
