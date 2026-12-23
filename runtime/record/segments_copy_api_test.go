package record_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jinhuang712/gotato/internal/journaltest"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/store"
)

// A fork copies the Segments of its parent's Context, each naming the parent's
// Session in its Source. They are stored in the fork's own log, so a load of
// the fork finds them after a later Checkpoint too.
func TestForkCopiesSegments(t *testing.T) {
	t.Parallel()
	for name, st := range segmentStores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			parent := record.New(record.WithID("parent-1"))
			_ = parent.Append(idMessage("u1", "user", "one"))
			if _, err := parent.CloseWithoutCheckpoint(rendered(0, "first", "reply")); err != nil {
				t.Fatal(err)
			}
			if err := parent.CheckpointSegments(core.CompactionWhyOnDemand, []int{1}, []models.Message{idMessage("u2", "user", "two")}, nil); err != nil {
				t.Fatal(err)
			}
			child := record.Fork(parent, record.WithID("child-1"))
			segments := child.Segments()
			if len(segments) != 1 || segments[0].Number != 1 || segments[0].Source.SessionID != "parent-1" || child.NextSegment() != 2 || child.Len() != 3 {
				t.Fatalf("fork: Segments %+v, next %d, %d Messages", segments, child.NextSegment(), child.Len())
			}
			if parent.Segments()[0].Source.SessionID != "" {
				t.Fatal("forking changed the parent's Segment")
			}
			writer, err := store.CreateWriter(ctx, st, child, "instance-a")
			if err != nil {
				t.Fatal(err)
			}
			journaltest.Commit(t, writer, idMessage("u3", "user", "three"))
			if _, err := writer.Record().CloseWithoutCheckpoint(rendered(0, "second", "reply two")); err != nil {
				t.Fatal(err)
			}
			if err := writer.Record().CheckpointSegments(core.CompactionWhyOnDemand, []int{1, 2}, nil, nil); err != nil {
				t.Fatal(err)
			}
			if err := writer.Flush(ctx); err != nil {
				t.Fatal(err)
			}
			reopened, err := store.Open(ctx, st, "child-1")
			if err != nil {
				t.Fatal(err)
			}
			got := reopened.Segments()
			if len(got) != 2 || got[0].Source.SessionID != "parent-1" || got[1].Number != 2 || got[1].Source.SessionID != "" || reopened.Len() != 4 {
				t.Fatalf("reopened fork: %+v, %d Messages", got, reopened.Len())
			}
			// A load from the fork's first Entry reads the same.
			view, err := store.View(ctx, st, "child-1")
			if err != nil || view.Len() != 4 {
				t.Fatalf("View = %v, %v", view, err)
			}
		})
	}
}

func TestADocumentKeepsSegments(t *testing.T) {
	t.Parallel()
	rec := record.New()
	_ = rec.Append(idMessage("u1", "user", "one"))
	if _, err := rec.CloseWithoutCheckpoint(rendered(0, "first", "reply")); err != nil {
		t.Fatal(err)
	}
	if err := rec.CheckpointSegments(core.CompactionWhyOnDemand, []int{1}, rec.Tail(), nil); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(rec.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	var doc record.Document
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	back, err := record.FromDocument(doc)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Segments()) != 1 || back.Len() != rec.Len() || back.NextSegment() != 2 {
		t.Fatalf("loaded: %d Segments, %d Messages", len(back.Segments()), back.Len())
	}
}

// A Record that holds a Segment no Checkpoint lists keeps its number reserved
// while it lives; a Load reads the largest number from the Segments the
// Document lists.
func TestLoadReadsTheLargestListedSegmentNumber(t *testing.T) {
	t.Parallel()
	rec := record.New(record.WithID("seg-max"))
	if _, err := rec.CloseWithoutCheckpoint(rendered(0, "a", "b")); err != nil {
		t.Fatal(err)
	}
	if err := rec.CheckpointSegments(core.CompactionWhyOnDemand, []int{1}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := rec.CloseWithoutCheckpoint(rendered(0, "c", "d")); err != nil { // closed alone: number 2, listed by nothing
		t.Fatal(err)
	}
	if rec.NextSegment() != 3 {
		t.Fatalf("NextSegment = %d, want 3", rec.NextSegment())
	}
	doc := rec.Snapshot()
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var back record.Document
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	loaded, err := record.FromDocument(back)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.NextSegment() != 2 {
		t.Fatalf("NextSegment after Load = %d, want 2, one more than the largest listed Segment", loaded.NextSegment())
	}
}
