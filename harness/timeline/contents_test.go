package timeline_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// numbersOf are the Segments in force, by number.
func numbersOf(s *timeline.State) []int {
	var out []int
	for _, segment := range s.Contents().Segments {
		out = append(out, segment.Number)
	}
	return out
}

// segmentTokens is what the runtime says that messages weigh as a Segment.
func segmentTokens(t *testing.T, messages []models.Message) int {
	t.Helper()
	report, err := record.Inspect(t.Context(), nil, core.ContextSnapshot{Messages: messages}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tokens := 0
	for _, part := range report.Parts {
		if part.Kind == core.ContextPartKindSegment {
			tokens = part.Tokens
		}
	}
	return tokens
}

// inheritedSegment is a Segment that a fork starts with.
func inheritedSegment() core.Segment {
	from := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	segment := core.Segment{
		Number: 1, From: from, To: from.Add(time.Minute), Recap: "First recap",
		Source:   core.SegmentSource{FromNumber: 2, ToNumber: 12},
		Messages: []models.Message{models.UserMessage("字"), models.AssistantMessage("a")},
	}
	segment.Messages[0].ID, segment.Messages[1].ID = "segment-1-1", "segment-1-2"
	return segment
}

// The Segments in force are those of the last compaction, fork or going back,
// a merged one with the Recaps of those it stands for, and each compaction's
// Item says why it was done.
func TestContentsFollowTheCheckpoints(t *testing.T) {
	q, one := newSeq(), inheritedSegment()
	s := fold([]core.Event{
		core.SessionCreated{Header: q.stored(), Segments: []int{1}, Messages: []models.Message{models.UserMessage("go on")}},
		core.SegmentClosed{Header: q.stored(), Segment: one},
	})
	want := &timeline.Contents{Checkpoint: true, Retained: 1, Segments: []timeline.Segment{
		{Number: 1, From: one.From, To: one.To, Recap: one.Recap, Tokens: segmentTokens(t, one.Messages)},
	}}
	if got := s.Contents(); !reflect.DeepEqual(got, want) {
		t.Fatalf("a fork holds %+v, want %+v", got, want)
	}

	merge := []core.MergedSegment{{Number: 1, Source: one.Source}, {Number: 2}}
	applyAll(s, []core.Event{
		core.SegmentClosed{Header: q.stored(), Segment: core.Segment{Number: 2, Recap: "Second recap"}},
		core.CompactionEnded{Header: q.stored(), Segments: []int{1, 2}, Compaction: &core.Compaction{Segment: 2}, Why: core.CompactionWhyOnDemand},
	})
	kept := q.number
	applyAll(s, []core.Event{
		core.SegmentClosed{Header: q.stored(), Segment: core.Segment{Number: 3}},
		core.CompactionEnded{Header: q.stored(), Segments: []int{1, 2, 3}, Compaction: &core.Compaction{Segment: 3}},
		core.SegmentClosed{Header: q.stored(), Segment: core.Segment{Number: 4, Merged: merge}},
	})
	if got := numbersOf(s); !slices.Equal(got, []int{1, 2, 3}) {
		t.Fatalf("before the merge ended the Segments are %v", got)
	}
	s.Apply(core.CompactionEnded{Header: q.stored(), Segments: []int{4, 3}, Compaction: &core.Compaction{Segment: 4}, Why: core.CompactionWhyPastCeiling})
	if got := numbersOf(s); !slices.Equal(got, []int{4, 3}) {
		t.Fatalf("after the merge the Segments are %v", got)
	}
	merged := []timeline.MergedSegment{{MergedSegment: merge[0], Recap: "First recap"}, {MergedSegment: merge[1], Recap: "Second recap"}}
	if got := s.Contents().Segments[0].Merged; !reflect.DeepEqual(got, merged) {
		t.Errorf("the merged Segment stands for %+v, want %+v", got, merged)
	}
	if items := s.Items(); len(items) != 3 || items[0].Why != core.CompactionWhyOnDemand || items[2].Why != core.CompactionWhyPastCeiling {
		t.Errorf("the compactions are %+v", items)
	}
	s.Apply(core.SessionRewound{Header: q.stored(), Kept: kept, Segments: []int{1, 2}})
	if got := numbersOf(s); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("after going back the Segments are %v", got)
	}
}

// The parts are those of the last request, a Segment weighs what that request
// says, and what holds the same is the same value.
func TestContentsAreThoseOfTheLastRequest(t *testing.T) {
	parts := []core.ContextPart{
		{Kind: core.ContextPartKindTools, Name: "read", Tokens: 40},
		{Kind: core.ContextPartKindSegment, Name: "1", Tokens: 7},
	}
	q := newSeq()
	s := fold([]core.Event{
		core.ContextBuilt{Header: q.stored()},
		core.SegmentClosed{Header: q.stored(), Segment: core.Segment{Number: 1, Recap: "current"}},
		core.CompactionEnded{Header: q.stored(), Segments: []int{1}, Compaction: &core.Compaction{Segment: 1}},
		core.ContextBuilt{Header: q.stored(), Parts: parts},
	})
	got := s.Contents()
	want := &timeline.Contents{Parts: parts, Segments: []timeline.Segment{{Number: 1, Recap: "current", Tokens: 7}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the Context holds %+v, want %+v", got, want)
	}
	replayed := q.stored()
	replayed.Number = 2
	applyAll(s, []core.Event{
		core.SegmentClosed{Header: replayed, Segment: core.Segment{Number: 1, Recap: "old"}},
		core.MetadataChanged{Header: q.stored()},
		core.SegmentClosed{Header: q.stored(), Segment: core.Segment{Number: 2}},
	})
	if s.Contents() != got {
		t.Errorf("a replay, a setting or a Segment not in force changed the contents: %+v", s.Contents())
	}
}

// A compaction is in flight until it ends, or until what was doing it is gone:
// the Run, or the writer that a crash took.
func TestACompactionIsInFlightUntilItEnds(t *testing.T) {
	q := newSeq()
	for _, end := range []core.Event{
		core.CompactionEnded{Header: q.stored()}, core.CompactionFailed{Header: q.stored()},
		core.RunEnded{Header: q.stored(), Status: core.RunStatusFailed},
		core.SessionClaimed{Header: q.stored(), Why: core.ClaimWhyWriterGone},
	} {
		s := timeline.New()
		s.Apply(core.CompactionStarted{})
		if !s.Compacting() {
			t.Error("a compaction that started is not in flight")
		}
		s.Apply(end)
		if s.Compacting() {
			t.Errorf("a compaction is in flight after %s", end.Kind())
		}
	}
}
