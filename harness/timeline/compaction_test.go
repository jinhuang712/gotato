package timeline_test

import (
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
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

// A compaction's item says the Recap the model wrote of what it closed, and
// not the lines that tell the model how to read the Segment back; with no
// Recap it says nothing.
func TestACompactionItemSaysItsRecap(t *testing.T) {
	for _, recap := range []string{"## What happened\nThe window was split.", ""} {
		q := newSeq()
		segment := core.Segment{Number: 1, Recap: "\n" + recap + "\n", Messages: []models.Message{
			models.UserMessage("<segment n=\"1\">\nread_segment(1) returns the segment in full.\n</segment>"),
			models.UserMessage("<recap n=\"1\">\n" + recap + "\n</recap>"),
		}}
		s := fold([]core.Event{
			core.SessionCreated{Header: q.stored()},
			core.SegmentClosed{Header: q.stored(), Segment: segment},
			core.CompactionEnded{Header: q.stored(), Compaction: &core.Compaction{Segment: 1}},
		})
		var got []string
		for _, it := range s.Items() {
			if it.Kind == timeline.ItemCompaction {
				got = append(got, it.Text)
			}
		}
		if !slices.Equal(got, []string{recap}) {
			t.Errorf("the compaction's items say %q, want %q", got, recap)
		}
	}
}

// CompactionStarted closes an open streaming reply (such as a refused reply
// before overflow compaction) and stops live speed tracking.
func TestCompactionStartedClosesOpenReply(t *testing.T) {
	q := newSeq()
	s := timeline.New()
	applyAll(s, []core.Event{
		core.RunStarted{Header: q.stored()},
		core.TurnStarted{Header: q.stored()},
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "partial"},
		core.CompactionStarted{Header: q.stored(), Why: core.CompactionWhyOverflow},
	})
	if got := s.Run().Activity; got != timeline.ActivityCompacting {
		t.Errorf("activity = %v, want compacting", got)
	}
	if s.LiveSpeed().Active {
		t.Errorf("live speed still active during compaction: %+v", s.LiveSpeed())
	}
	for _, it := range s.Items() {
		if it.Streaming {
			t.Errorf("item %+v still streaming after compaction_started", it)
		}
	}
}

// CompactionEnded records Elapsed on the compaction Item (preferring
// Compaction.ElapsedMS and falling back to timestamps for older Records) and
// on its recap row in the usage ledger.
func TestCompactionItemRecordsElapsed(t *testing.T) {
	q := newSeq()
	usage := models.Usage{InputTokens: 1000, OutputTokens: 50}
	s := fold([]core.Event{
		core.SessionCreated{Header: q.stored()},
		core.CompactionStarted{Header: q.stored(), Why: core.CompactionWhyPastSoftCeiling},
		core.CompactionEnded{Header: q.stored(), Compaction: &core.Compaction{Segment: 1, ElapsedMS: 12500, RecapElapsedMS: 12100, RecapUsage: &usage}},
		core.CompactionStarted{Header: q.stored(), Why: core.CompactionWhyOnDemand},
		core.CompactionEnded{Header: q.stored(), Compaction: &core.Compaction{Segment: 2}},
	})
	var items []*timeline.Item
	for _, it := range s.Items() {
		if it.Kind == timeline.ItemCompaction {
			items = append(items, it)
		}
	}
	if len(items) != 2 {
		t.Fatalf("compaction items = %d, want 2", len(items))
	}
	if items[0].Elapsed != 12500*time.Millisecond {
		t.Errorf("item 0 elapsed = %v, want 12.5s", items[0].Elapsed)
	}
	if items[1].Elapsed != tick {
		t.Errorf("item 1 fallback elapsed = %v, want %v", items[1].Elapsed, tick)
	}
	reqs := s.Requests()
	if len(reqs) != 1 || reqs[0].Elapsed != 12500*time.Millisecond || reqs[0].ReplyElapsed != 12100*time.Millisecond {
		t.Errorf("recap ledger row = %+v", reqs)
	}
}
