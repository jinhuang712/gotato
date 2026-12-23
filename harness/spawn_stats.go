package harness

import (
	"strconv"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// spawnStats observes a synchronous spawned Session's live Events and emits
// zero-token telemetry into ToolResult.Metadata (dropped before the model).
type spawnStats struct {
	mu         sync.Mutex
	startedAt  time.Time
	runStarted bool
	latencyMS  float64
	turns      int
	toolCalls  int
	usage      models.Usage
	peakInput  uint64
}

func newSpawnStats(startedAt time.Time) *spawnStats {
	return &spawnStats{startedAt: startedAt}
}

func (s *spawnStats) observe(e core.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch ev := e.(type) {
	case core.RunStarted:
		if !s.runStarted {
			s.runStarted = true
			s.latencyMS = millisSince(s.startedAt)
		}
	case core.ReplyEnded:
		s.turns++
		s.addUsage(ev.Message.Usage)
	case core.ReplyCutOff:
		s.turns++
		s.addUsage(ev.Message.Usage)
	case core.ToolStarted:
		s.toolCalls++
	case core.CompactionEnded:
		if ev.Compaction != nil && ev.Compaction.RecapUsage != nil {
			s.addUsage(*ev.Compaction.RecapUsage)
		}
	case core.CompactionFailed:
		if ev.RecapUsage != nil {
			s.addUsage(*ev.RecapUsage)
		}
	}
}

func (s *spawnStats) addUsage(u models.Usage) {
	s.usage = s.usage.Add(u)
	s.peakInput = max(s.peakInput, u.InputTokens)
}

func (s *spawnStats) writeMetadata(meta map[string]string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runStarted {
		meta[contract.MetaSpawnLatencyMS] = formatLatencyMS(s.latencyMS)
	}
	if s.turns > 0 {
		meta[contract.MetaChildTurns] = strconv.Itoa(s.turns)
		meta[contract.MetaInputTokens] = strconv.FormatUint(s.usage.InputTokens, 10)
		meta[contract.MetaOutputTokens] = strconv.FormatUint(s.usage.OutputTokens, 10)
	}
	if s.toolCalls > 0 {
		meta[contract.MetaChildToolCalls] = strconv.Itoa(s.toolCalls)
	}
	if s.usage.CacheReadTokens > 0 {
		meta[contract.MetaCacheReadTokens] = strconv.FormatUint(s.usage.CacheReadTokens, 10)
	}
	if s.usage.CacheWriteTokens > 0 {
		meta[contract.MetaCacheWriteTokens] = strconv.FormatUint(s.usage.CacheWriteTokens, 10)
	}
	if s.peakInput > 0 {
		meta[contract.MetaChildPeakTokens] = strconv.FormatUint(s.peakInput, 10)
	}
}

func spawnEventHook(stats *spawnStats, progress models.ToolProgressFunc) func(core.Event) {
	var forward func(core.Event)
	if progress != nil {
		forward = forwardSpawnProgress(progress)
	}
	if stats == nil {
		return forward
	}
	return func(e core.Event) {
		stats.observe(e)
		if forward != nil {
			forward(e)
		}
	}
}

func millisSince(start time.Time) float64 {
	return float64(time.Since(start)) / float64(time.Millisecond)
}

func formatLatencyMS(ms float64) string {
	return strconv.FormatFloat(ms, 'f', 2, 64)
}
