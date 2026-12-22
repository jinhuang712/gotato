package timeline_test

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// A compaction that ends after the Run it started in is timed from its start.
func TestACompactionThatOutlivesItsRunIsTimed(t *testing.T) {
	q := newSeq()
	s := fold([]core.Event{
		core.RunStarted{Header: q.stored()},
		core.CompactionStarted{Header: q.stored()},
		core.RunEnded{Header: q.stored(), Status: core.RunStatusCompleted},
	})
	if got := s.Run().Activity; got != timeline.ActivityIdle {
		t.Errorf("after the Run the activity is %s, want %s", got, timeline.ActivityIdle)
	}
	s.Apply(core.CompactionEnded{Header: q.stored(), Compaction: &core.Compaction{}})
	wantKinds(t, s, timeline.ItemCompaction)
	if got := s.Items()[0].Elapsed; got != 2*tick {
		t.Errorf("the compaction took %v, want %v", got, 2*tick)
	}
}
