package window

import (
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

func inspectionHeaderAt(n uint64) core.Header { return core.Header{Number: n} }

func TestContextHistoryFollowsCheckpoints(t *testing.T) {
	cv := newConversation("s1", func() {})
	h := &cv.history
	one := core.Segment{
		Number: 1, From: fixedNow, To: fixedNow.Add(time.Minute), Recap: "First recap",
		Source:   core.SegmentSource{FromNumber: 2, ToNumber: 12},
		Messages: []models.Message{models.UserMessage("字"), models.AssistantMessage("a")},
	}
	one.Messages[0].ID, one.Messages[1].ID = "segment-1-1", "segment-1-2"
	cv.drain(&feed{anew: true, inbox: []core.Event{
		core.SessionCreated{Header: inspectionHeaderAt(1), Segments: []int{1}},
		core.SegmentClosed{Header: inspectionHeaderAt(2), Segment: one},
	}})
	report, err := record.Inspect(t.Context(), nil, core.ContextSnapshot{Messages: one.Messages}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var tokens int
	for _, part := range report.Parts {
		if part.Kind == core.ContextPartKindSegment {
			tokens = part.Tokens
		}
	}
	got := h.segments[1]
	if !slices.Equal(h.active, []int{1}) || got.Number != 1 || got.From != one.From || got.To != one.To ||
		got.Source != one.Source || got.Recap != one.Recap || got.Tokens != tokens {
		t.Fatalf("inherited %v, segment %+v, want %d tokens", h.active, got, tokens)
	}

	merge := []core.MergedSegment{{Number: 1, Source: one.Source}, {Number: 2}}
	cv.drain(&feed{inbox: []core.Event{
		core.SegmentClosed{Header: inspectionHeaderAt(3), Segment: core.Segment{Number: 2}},
		core.CompactionEnded{Header: inspectionHeaderAt(4), Segments: []int{1, 2}, Compaction: &core.Compaction{Segment: 2}, Why: core.CompactionWhyOnDemand},
		core.SegmentClosed{Header: inspectionHeaderAt(5), Segment: core.Segment{Number: 3}},
		core.CompactionEnded{Header: inspectionHeaderAt(6), Segments: []int{1, 2, 3}, Compaction: &core.Compaction{Segment: 3}},
		core.SegmentClosed{Header: inspectionHeaderAt(7), Segment: core.Segment{Number: 4, Merged: merge}},
	}})
	if !slices.Equal(h.active, []int{1, 2, 3}) {
		t.Fatalf("changed active segments before the checkpoint: %v", h.active)
	}
	cv.drain(&feed{inbox: []core.Event{
		core.CompactionEnded{Header: inspectionHeaderAt(8), Segments: []int{4, 3}, Compaction: &core.Compaction{Segment: 4}, Why: core.CompactionWhyPastCeiling},
	}})
	if !slices.Equal(h.active, []int{4, 3}) || !slices.Equal(h.segments[4].Merged, merge) || h.segments[1].Recap != one.Recap {
		t.Fatalf("merge lost the checkpoint order or originals: %+v", h)
	}
	rows := compactionItems(cv.state())
	if len(rows) != 3 || h.reasons[rows[0].Compaction] != core.CompactionWhyOnDemand || h.reasons[rows[2].Compaction] != core.CompactionWhyPastCeiling {
		t.Fatalf("compaction rows %v have reasons %v", rows, h.reasons)
	}
	cv.drain(&feed{inbox: []core.Event{
		core.SessionRewound{Header: inspectionHeaderAt(9), Kept: 4, Segments: []int{1, 2}},
	}})
	if !slices.Equal(h.active, []int{1, 2}) || !slices.Equal(compactionItems(cv.state()), rows[:1]) {
		t.Fatalf("rewound to %v, rows %v", h.active, compactionItems(cv.state()))
	}
}

func TestContextHistoryFollowsAcceptedEvents(t *testing.T) {
	cv := newConversation("s1", func() {})
	h := &cv.history
	parts := []core.ContextPart{{Kind: core.ContextPartKindTools, Name: "read", Tokens: 40}}
	cv.drain(&feed{inbox: []core.Event{
		core.ContextBuilt{Header: inspectionHeaderAt(1)},
		core.ContextBuilt{Header: inspectionHeaderAt(2), Parts: parts},
		core.SegmentClosed{Header: inspectionHeaderAt(3), Segment: core.Segment{Number: 1, Recap: "current"}},
		core.CompactionEnded{Header: inspectionHeaderAt(4), Segments: []int{1}, Compaction: &core.Compaction{Segment: 1}},
	}})
	rev := h.revision
	cv.drain(&feed{inbox: []core.Event{
		core.ContextBuilt{Header: inspectionHeaderAt(1)},
		core.SegmentClosed{Header: inspectionHeaderAt(3), Segment: core.Segment{Number: 1, Recap: "old"}},
		core.MetadataChanged{Header: inspectionHeaderAt(5)},
	}})
	if rev == 0 || h.revision != rev || !slices.Equal(h.parts, parts) || h.segments[1].Recap != "current" {
		t.Fatalf("replay or unrelated events changed the inspection: %+v", h)
	}
	cv.drain(&feed{anew: true})
	if h.revision <= rev || len(h.parts)+len(h.segments)+len(h.active)+len(h.reasons) != 0 {
		t.Fatalf("reset retained the old inspection: %+v", h)
	}
}
