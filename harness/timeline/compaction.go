package timeline

import (
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
)

// compactionWatch follows the compaction in flight.
type compactionWatch struct {
	running bool
	// startedAt outlives the end of a Run, so a compaction that ends after its
	// Run is still timed.
	startedAt time.Time
	// closed is the last Segment closed, until its compaction ends.
	closed core.Segment
}

func (w *compactionWatch) start(at time.Time) { w.running, w.startedAt = true, at }

// stop ends the compaction in flight and returns when it started, or the zero
// time when that is not known.
func (w *compactionWatch) stop() time.Time {
	startedAt := w.startedAt
	w.running, w.startedAt = false, time.Time{}
	return startedAt
}

// takeRecap returns the Recap of the Segment c closed, or "" when that is not
// the last one closed, and forgets the Segment.
func (w *compactionWatch) takeRecap(c *core.Compaction) string {
	closed := w.closed
	w.closed = core.Segment{}
	if c == nil || c.Segment != closed.Number {
		return ""
	}
	return strings.TrimSpace(closed.Recap)
}

func (s *State) compactionEnded(e core.CompactionEnded) {
	startedAt := s.compaction.stop()
	// History lists every compaction so far; a Checkpoint without it adds one.
	s.context.Compactions = max(s.context.Compactions+1, len(e.History))
	s.contents.startFrom(e.Segments, len(e.Messages))
	s.turns.compactionSeen()
	if e.Compaction != nil {
		s.turns.recapUsed(recapRecordOf(e))
	}
	s.add(&Item{
		Kind: ItemCompaction, At: e.Time, Compaction: e.Compaction, Why: e.Why, Text: s.compaction.takeRecap(e.Compaction),
		Elapsed: compactionElapsed(e.Compaction, startedAt, e.Time),
	}, "compaction:"+keyOf("", e.Number))
}

func compactionElapsed(c *core.Compaction, startedAt, endedAt time.Time) time.Duration {
	if c != nil && c.ElapsedMS > 0 {
		return elapsedMS(c.ElapsedMS)
	}
	if !startedAt.IsZero() && endedAt.After(startedAt) {
		return endedAt.Sub(startedAt)
	}
	return 0
}

func recapRecordOf(e core.CompactionEnded) recapRecord {
	return recapRecord{
		run: e.Running, at: e.Time, usage: e.Compaction.RecapUsage, segment: e.Compaction.Segment,
		elapsed: elapsedMS(e.Compaction.ElapsedMS), replyElapsed: elapsedMS(e.Compaction.RecapElapsedMS),
	}
}
