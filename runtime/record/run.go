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

// runTotals is the Run records of a Record and what they add up to. The
// Record's lock guards it.
type runTotals struct {
	// runs are the Runs the Record has read or run. baseRuns counts the Runs
	// of a Record loaded from its last Checkpoint whose Run records are before
	// it and were not read.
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

// runningID returns the ID of the Run that started and never ended, or empty
// when no Run is open.
func (s *Record) runningID() models.RunID {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.totals.running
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
// none, and adds its usage to the Record's. The caller holds the lock.
func (s *Record) endRun(run RunInfo) {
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
	s.totals.usage.InputTokens += run.Usage.InputTokens
	s.totals.usage.OutputTokens += run.Usage.OutputTokens
	s.totals.usage.TotalTokens += run.Usage.TotalTokens
	s.totals.usage.CacheReadTokens += run.Usage.CacheReadTokens
	s.totals.usage.CacheWriteTokens += run.Usage.CacheWriteTokens
}

// noteEnd notes run as the last that ended, unless a later one is. The caller
// holds the lock.
func (s *Record) noteEnd(run RunInfo) {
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

// interruptRun ends a Run that started and never ended, because the writer
// that ran it stopped, as failed with "interrupted".
func (s *Record) interruptRun(runID models.RunID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.interruptRunLocked(runID)
}

// interruptRunLocked ends runID as failed with "interrupted". The caller holds
// the lock.
func (s *Record) interruptRunLocked(runID models.RunID) {
	header := s.header()
	header.RunID = runID
	ended := core.RunEnded{Header: header, Status: core.RunStatusFailed, Cause: "interrupted"}
	s.endRun(runEnded(ended))
	s.touch()
	s.emit(ended)
}

// Usage returns the aggregated usage across recorded Runs.
func (s *Record) Usage() models.Usage {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.totals.usage
}
