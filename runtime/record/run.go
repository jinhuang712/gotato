package record

import (
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// lastReplyBytes is how much of a reply the listing view holds.
const lastReplyBytes = 1000

// runTotals is the Run records of a Record and what they add up to.
type runTotals struct {
	// runs are the Runs the Record has read or run. baseRuns counts the Runs
	// of a Record loaded from its last Checkpoint whose Run records are before
	// it and were not read, and the open Run of a Document (forgetOpen).
	runs     []RunInfo
	baseRuns int
	// running is the Run that started and has not ended.
	running models.RunID
	usage   models.Usage
	// lastRunEnd is when the last Run that ended did; a Checkpoint keeps it,
	// so a Record loaded from it knows it too.
	lastRunEnd time.Time
	// ended is the Run that ended at lastRunEnd, and endedReply the start of
	// the last text of it, for the listing view. No Checkpoint keeps them, so
	// a Record loaded from one takes them from its Header.
	ended      RunInfo
	endedReply string
}

// count is how many Runs the Record has had, read or not.
func (t *runTotals) count() int { return t.baseRuns + len(t.runs) }

// forgetOpen makes the imported Run history: it is counted, and its record, when
// there is one, is dropped. One that has none is counted in baseRuns already.
func (t *runTotals) forgetOpen(imported models.RunID) {
	held := len(t.runs)
	t.runs = slices.DeleteFunc(t.runs, func(run RunInfo) bool { return run.RunID == imported && run.Status == core.RunStatusRunning })
	t.baseRuns += held - len(t.runs)
	if t.running == imported {
		t.running = ""
	}
}

// knownEnd is lastRunEnd for a Document: nil when it is zero and no Run record
// would say otherwise.
func (t *runTotals) knownEnd() *time.Time {
	end := t.lastRunEnd
	if end.IsZero() && !slices.ContainsFunc(t.runs, func(run RunInfo) bool { return !run.EndedAt.IsZero() }) {
		return nil
	}
	return &end
}

func runStarted(e core.RunStarted) RunInfo {
	return RunInfo{RunID: e.RunID, Status: core.RunStatusRunning, StartedAt: e.Time.UTC(), RequestID: e.RequestID}
}

func runEnded(e core.RunEnded) RunInfo {
	return RunInfo{
		RunID: e.RunID, Status: e.Status, Error: string(e.Cause), StopReason: e.StopReason,
		EndedAt: e.Time.UTC(), Turns: e.Turns, ToolCalls: e.ToolCalls, Usage: e.Usage,
	}
}

// Runs returns the Run records.
func (s *Record) Runs() []RunInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.totals.runs)
}

// LastRunEnd returns when the last Run that ended did: the Session's last busy
// time. It is the zero time when no Run has ended. A Checkpoint keeps it, so a
// Record loaded from its last Checkpoint knows it too.
func (s *Record) LastRunEnd() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.totals.lastRunEnd
}

// endRun finalizes the Run record with run's RunID, or adds run when there is
// none, and adds its usage to the Record's.
func (s *state) endRun(run RunInfo) {
	found := false
	for i, old := range slices.Backward(s.totals.runs) {
		if old.RunID != run.RunID {
			continue
		}
		run.StartedAt = old.StartedAt
		run.RequestID = old.RequestID
		s.totals.runs[i] = run
		found = true
		break
	}
	if !found {
		// A Run whose start was not read started before the Checkpoint the
		// Record was loaded from, which counts it already.
		s.totals.baseRuns--
		s.totals.runs = append(s.totals.runs, run)
	}
	if s.totals.running == run.RunID {
		s.totals.running = ""
	}
	s.noteEnd(run)
	s.totals.usage = s.totals.usage.Add(run.Usage)
}

// noteEnd notes run as the last that ended, unless a later one is.
func (s *state) noteEnd(run RunInfo) {
	if !run.EndedAt.After(s.totals.lastRunEnd) {
		return
	}
	s.totals.lastRunEnd = run.EndedAt
	s.totals.ended, s.totals.endedReply = run, ""
	for _, message := range slices.Backward(s.messages) {
		if message.Role != models.RoleAssistant {
			continue
		}
		if message.RunID != run.RunID {
			return
		}
		if reply := strings.TrimSpace(models.TextOf(message)); reply != "" {
			s.totals.endedReply = strings.TrimSpace(reply[:text.Cut(reply, lastReplyBytes)])
			return
		}
	}
}

// noteLastEnd notes when the last Run of a Document ended, and which of its Run
// records is that Run's, if any is. The records alone say so when end is nil.
func (s *state) noteLastEnd(end *time.Time) {
	for _, run := range s.totals.runs {
		// [CONTRACT] a Session that went back still holds the Runs it left behind, and none of them is its last.
		if end == nil || run.EndedAt.Equal(*end) {
			s.noteEnd(run)
		}
	}
	if end != nil {
		s.totals.lastRunEnd = end.UTC()
	}
}

// Usage returns the aggregated usage across recorded Runs.
func (s *Record) Usage() models.Usage {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.totals.usage
}
