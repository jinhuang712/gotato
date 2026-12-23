package record_test

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/internal/journaltest"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/store"
)

// closeAndList closes a Segment of two Messages and lists it after the earlier
// ones, the way a compaction does.
func closeAndList(t *testing.T, rec *record.Record, texts ...string) core.Segment {
	t.Helper()
	closed, err := rec.CloseSegment(core.CompactionWhyOnDemand, rendered(0, texts...), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return closed
}

func mergedOf(numbers ...int) core.Segment {
	segment := core.Segment{}
	for _, n := range numbers {
		segment.Merged = append(segment.Merged, core.MergedSegment{Number: n})
	}
	segment.Messages = []models.Message{idMessage("merged-1", "user", "<segment>merged</segment>")}
	segment.Recap = "## What happened\n- merged"
	return segment
}

// A merge replaces the oldest Segments with one merged Segment that opens the
// Context; the Segments after keep their bytes, and a load reads the same.
func TestMergeSegmentsPutsOneMergedSegmentFirst(t *testing.T) {
	t.Parallel()
	for name, st := range segmentStores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			writer, err := store.CreateWriter(ctx, st, record.New(record.WithID("merge-1")), "instance-a")
			if err != nil {
				t.Fatal(err)
			}
			rec := writer.Record()
			closeAndList(t, rec, "one", "r1")
			closeAndList(t, rec, "two", "r2")
			closeAndList(t, rec, "three", "r3")
			journaltest.Commit(t, writer, idMessage("tail-1", "user", "the tail"))
			keptBefore, _ := json.Marshal(rec.Segments()[2].Messages)

			merged, err := rec.MergeSegments(core.CompactionWhyPastBudget, mergedOf(1, 2), []int{1, 2}, rec.Tail(), &core.Compaction{Segment: 4, Merged: []int{1, 2}})
			if err != nil || merged.Number != 4 || merged.Rendered != 1 {
				t.Fatalf("MergeSegments = %+v, %v; want segment 4 rendered by 1 Message", merged, err)
			}
			numbers := func(r *record.Record) (out []int) {
				for _, segment := range r.Segments() {
					out = append(out, segment.Number)
				}
				return out
			}
			if got := numbers(rec); !reflect.DeepEqual(got, []int{4, 3}) {
				t.Fatalf("Segments = %v, want the merged 4 first, then 3", got)
			}
			if err := writer.Flush(ctx); err != nil {
				t.Fatal(err)
			}
			reopened, err := store.Open(ctx, st, "merge-1")
			if err != nil {
				t.Fatal(err)
			}
			if got := numbers(reopened); !reflect.DeepEqual(got, []int{4, 3}) {
				t.Fatalf("reopened Segments = %v", got)
			}
			if kept, _ := json.Marshal(reopened.Segments()[1].Messages); !bytes.Equal(kept, keptBefore) {
				t.Fatal("the Segment a merge left alone changed its bytes")
			}
			var texts []string
			for _, message := range reopened.Messages() {
				texts = append(texts, models.TextOf(message))
			}
			if got := strings.Join(texts, "|"); got != "<segment>merged</segment>|three|r3|the tail" {
				t.Fatalf("Context = %s", got)
			}
			if got := reopened.Segments()[0].Numbers(); !reflect.DeepEqual(got, []int{1, 2}) {
				t.Fatalf("the merged Segment stands for %v", got)
			}
			if reopened.NextSegment() != 5 {
				t.Fatalf("next Segment = %d, want 5", reopened.NextSegment())
			}
			if c := reopened.Compactions(); len(c) != 1 || !reflect.DeepEqual(c[0].Merged, []int{1, 2}) {
				t.Fatalf("Compactions = %+v", c)
			}

			// The next merge takes the merged Segment with the oldest after it.
			if _, err := reopened.MergeSegments(core.CompactionWhyPastBudget, mergedOf(1, 2, 3), []int{4, 3}, reopened.Tail(), nil); err != nil {
				t.Fatal(err)
			}
			if got := numbers(reopened); !reflect.DeepEqual(got, []int{5}) {
				t.Fatalf("Segments after the second merge = %v", got)
			}
		})
	}
}

// A merge replaces the Context's first Segments, names the Segments it stands
// for, and leaves the merged Segment first: anything else is refused, and
// nothing is written.
func TestMergeSegmentsRefusesWhatIsNotAMerge(t *testing.T) {
	t.Parallel()
	rec := record.New(record.WithID("merge-2"))
	closeAndList(t, rec, "one", "r1")
	closeAndList(t, rec, "two", "r2")
	closeAndList(t, rec, "three", "r3")
	events := len(rec.Events())
	for name, tc := range map[string]struct {
		merged   core.Segment
		replaces []int
	}{
		"no Segments named":        {core.Segment{Messages: mergedOf(1).Messages}, []int{1}},
		"nothing replaced":         {mergedOf(1), nil},
		"not the first Segments":   {mergedOf(2, 3), []int{2, 3}},
		"more than the Context":    {mergedOf(1, 2, 3, 4), []int{1, 2, 3, 4}},
		"a number already closed":  {func() core.Segment { s := mergedOf(1, 2); s.Number = 3; return s }(), []int{1, 2}},
		"out of order replacement": {mergedOf(1, 2), []int{2, 1}},
	} {
		if _, err := rec.MergeSegments(core.CompactionWhyPastBudget, tc.merged, tc.replaces, rec.Tail(), nil); !models.IsCode(err, models.CodeInvalidArgument) {
			t.Errorf("%s: error = %v, want invalid_argument", name, err)
		}
	}
	if len(rec.Events()) != events || len(rec.Segments()) != 3 {
		t.Fatalf("a refused merge changed the Record: %d Events, %d Segments", len(rec.Events()), len(rec.Segments()))
	}
	// A merged Segment is never closed as an ordinary one, and never listed
	// after another Segment.
	if _, err := rec.CloseSegment(core.CompactionWhyOnDemand, mergedOf(1), nil, nil); err == nil {
		t.Error("CloseSegment accepted a merged Segment")
	}
	merged, err := rec.CloseWithoutCheckpoint(mergedOf(1, 2))
	if err != nil {
		t.Fatal(err)
	}
	if err := rec.CheckpointSegments(core.CompactionWhyOnDemand, []int{1, merged.Number}, nil, nil); err == nil {
		t.Error("a merged Segment was listed after another Segment")
	}
}

// A fork inherits the merged Segment with where each Segment it stands for can
// be read: the parent's Record.
func TestAForkKeepsWhereTheMergedSegmentsCanBeRead(t *testing.T) {
	t.Parallel()
	rec := record.New(record.WithID("merge-parent"))
	closeAndList(t, rec, "one", "r1")
	closeAndList(t, rec, "two", "r2")
	merged := mergedOf(1, 2)
	merged.Merged[0].Source = core.SegmentSource{FromNumber: 3, ToNumber: 6}
	if _, err := rec.MergeSegments(core.CompactionWhyPastBudget, merged, []int{1, 2}, rec.Tail(), nil); err != nil {
		t.Fatal(err)
	}
	child := record.Fork(rec, record.WithID("merge-child"))
	got := child.Segments()
	if len(got) != 1 || len(got[0].Merged) != 2 || got[0].Merged[0].Source.SessionID != "merge-parent" || got[0].Merged[0].Source.FromNumber != 3 {
		t.Fatalf("the fork's merged Segment = %+v", got)
	}
}
