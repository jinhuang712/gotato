package timeline

import (
	"strings"

	"github.com/jinhuang712/gotato/core"
)

// compactionWatch follows the compaction in flight.
type compactionWatch struct {
	running bool
	// closed is the last Segment closed, until its compaction ends.
	closed core.Segment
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
	s.compaction.running = false
	// History lists every compaction so far; a Checkpoint without it adds one.
	s.context.Compactions = max(s.context.Compactions+1, len(e.History))
	s.contents.startFrom(e.Segments, len(e.Messages))
	s.turns.compactionSeen()
	item := &Item{Kind: ItemCompaction, At: e.Time, Compaction: e.Compaction, Why: e.Why, Text: s.compaction.takeRecap(e.Compaction)}
	if e.Compaction != nil {
		s.turns.recapUsed(recapRecordOf(e))
		item.Elapsed = elapsedMS(e.Compaction.ElapsedMS)
	}
	s.add(item, "compaction:"+keyOf("", e.Number))
}

func recapRecordOf(e core.CompactionEnded) recapRecord {
	return recapRecord{
		run: e.Running, at: e.Time, usage: e.Compaction.RecapUsage, segment: e.Compaction.Segment,
		elapsed: elapsedMS(e.Compaction.ElapsedMS), replyElapsed: elapsedMS(e.Compaction.RecapElapsedMS),
	}
}
