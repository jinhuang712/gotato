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
	return slices.Clone(s.runs)
}

// runningID returns the ID of the Run that started and never ended, or empty
// when no Run is open.
func (s *Record) runningID() models.RunID {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.running
}

// LastRunEnd returns when the last Run that ended did: the Session's last busy
// time. It is the zero time when no Run has ended. A Checkpoint keeps it, so a
// Record loaded from its last Checkpoint knows it too.
func (s *Record) LastRunEnd() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lastRunEnd
}

// endRun finalizes the Run record with run's RunID, or adds run when there is
// none, and adds its usage to the Record's. The caller holds the lock.
func (s *Record) endRun(run RunInfo) {
	found := false
	for i, old := range slices.Backward(s.runs) {
		if old.RunID != run.RunID {
			continue
		}
		run.StartedAt = old.StartedAt
		run.RequestID = old.RequestID
		s.runs[i] = run
		found = true
		break
	}
	if !found {
		// A Run whose start was not read started before the Checkpoint the
		// Record was loaded from, which counts it already.
		s.baseRuns--
		s.runs = append(s.runs, run)
	}
	if s.running == run.RunID {
		s.running = ""
	}
	s.noteEnd(run)
	s.usage.InputTokens += run.Usage.InputTokens
	s.usage.OutputTokens += run.Usage.OutputTokens
	s.usage.TotalTokens += run.Usage.TotalTokens
	s.usage.CacheReadTokens += run.Usage.CacheReadTokens
	s.usage.CacheWriteTokens += run.Usage.CacheWriteTokens
}

// noteEnd notes run as the last that ended, unless a later one is. The caller
// holds the lock.
func (s *Record) noteEnd(run RunInfo) {
	if !run.EndedAt.After(s.lastRunEnd) {
		return
	}
	s.lastRunEnd = run.EndedAt
	s.ended, s.endedReply = run, ""
	for _, message := range slices.Backward(s.messages) {
		if message.Role != models.RoleAssistant {
			continue
		}
		if message.RunID != run.RunID {
			return
		}
		if reply := strings.TrimSpace(models.TextOf(message)); reply != "" {
			s.endedReply = strings.TrimSpace(reply[:text.Cut(reply, lastReplyBytes)])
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
	return s.usage
}
