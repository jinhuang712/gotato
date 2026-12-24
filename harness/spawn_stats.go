package harness

import (
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// spawnStats observes a synchronous spawned Session's live Events and emits
// zero-token telemetry into ToolResult.Metadata (dropped before the model). It
// tells progress of each Turn and tool as they start.
type spawnStats struct {
	progress   models.ToolProgressFunc
	mu         sync.Mutex
	startedAt  time.Time
	runStarted bool
	latencyMS  float64
	turns      int
	toolCalls  int
	// replies is what the Run used and recaps what its compactions did, which
	// the total of a Run leaves out.
	replies, recaps models.Usage
	peakInput       uint64
}

func newSpawnStats(startedAt time.Time, progress models.ToolProgressFunc) *spawnStats {
	return &spawnStats{startedAt: startedAt, progress: progress}
}

// observe counts one Event of the Run, and tells of it.
func (s *spawnStats) observe(e core.Event) {
	s.count(e)
	if s.progress == nil {
		return
	}
	switch ev := e.(type) {
	case core.TurnStarted:
		s.progress(fmt.Sprintf("turn %d\n", ev.Turn))
	case core.ToolStarted:
		s.progress(fmt.Sprintf("running %s\n", ev.ToolID))
	}
}

func (s *spawnStats) count(e core.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch ev := e.(type) {
	case core.RunStarted:
		if !s.runStarted {
			s.runStarted = true
			s.latencyMS = millisSince(s.startedAt)
		}
	case core.TurnStarted:
		s.turns++
	case core.ReplyEnded:
		s.add(&s.replies, ev.Message.Usage)
	case core.ReplyCutOff:
		s.add(&s.replies, ev.Message.Usage)
	case core.RunEnded:
		// A reply that was replaced before its first text has no Event, and the
		// Run counts it.
		s.replies = ev.Usage
	case core.ToolStarted:
		s.toolCalls++
	case core.CompactionEnded:
		if ev.Compaction != nil && ev.Compaction.RecapUsage != nil {
			s.add(&s.recaps, *ev.Compaction.RecapUsage)
		}
	case core.CompactionFailed:
		if ev.RecapUsage != nil {
			s.add(&s.recaps, *ev.RecapUsage)
		}
	}
}

// add counts in sum what one model call used.
func (s *spawnStats) add(sum *models.Usage, u models.Usage) {
	*sum = sum.Add(u)
	s.peakInput = max(s.peakInput, u.InputTokens)
}

func (s *spawnStats) writeMetadata(meta map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	usage := s.replies.Add(s.recaps)
	if s.runStarted {
		meta[contract.MetaSpawnLatencyMS] = formatLatencyMS(s.latencyMS)
	}
	if s.turns > 0 {
		meta[contract.MetaChildTurns] = strconv.Itoa(s.turns)
		meta[contract.MetaInputTokens] = strconv.FormatUint(usage.InputTokens, 10)
		meta[contract.MetaOutputTokens] = strconv.FormatUint(usage.OutputTokens, 10)
	}
	if s.toolCalls > 0 {
		meta[contract.MetaChildToolCalls] = strconv.Itoa(s.toolCalls)
	}
	if usage.CacheReadTokens > 0 {
		meta[contract.MetaCacheReadTokens] = strconv.FormatUint(usage.CacheReadTokens, 10)
	}
	if usage.CacheWriteTokens > 0 {
		meta[contract.MetaCacheWriteTokens] = strconv.FormatUint(usage.CacheWriteTokens, 10)
	}
	if s.peakInput > 0 {
		meta[contract.MetaChildPeakTokens] = strconv.FormatUint(s.peakInput, 10)
	}
}

func millisSince(start time.Time) float64 {
	return float64(time.Since(start)) / float64(time.Millisecond)
}

func formatLatencyMS(ms float64) string {
	return strconv.FormatFloat(ms, 'f', 2, 64)
}
