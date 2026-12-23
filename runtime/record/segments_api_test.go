package record_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/internal/journaltest"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/store"
)

// A Segment is written once as its own Entry; the Checkpoint lists its number
// and keeps the tail, and a load resolves the number to the stored Messages.
func TestCheckpointSegmentsPointsToTheStoredSegment(t *testing.T) {
	t.Parallel()
	for name, st := range segmentStores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			writer, err := store.CreateWriter(ctx, st, record.New(record.WithID("seg-1")), "instance-a")
			if err != nil {
				t.Fatal(err)
			}
			rec := writer.Record()
			for _, message := range []models.Message{idMessage("u1", "user", "one"), idMessage("a1", "assistant", "ok one"), idMessage("u2", "user", "two"), idMessage("a2", "assistant", "ok two")} {
				journaltest.Commit(t, writer, message)
			}
			first, err := rec.CloseWithoutCheckpoint(rendered(0, "SEGMENT-ONE-TEXT", "reply"))
			if err != nil || first.Number != 1 || first.Rendered != 2 {
				t.Fatalf("CloseSegment = %+v, %v; want number 1 rendered by 2 Messages", first, err)
			}
			if len(rec.Segments()) != 0 {
				t.Fatal("a closed Segment is in the Context before a Checkpoint lists it")
			}
			if err := rec.CheckpointSegments(core.CompactionWhyPastCeiling, []int{1}, rec.Tail()[2:], &core.Compaction{Segment: 1, Recap: "none"}); err != nil {
				t.Fatal(err)
			}
			if err := writer.Flush(ctx); err != nil {
				t.Fatal(err)
			}
			journaltest.Commit(t, writer, idMessage("u3", "user", "three"))

			entries, err := st.Log(ctx, "seg-1", 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			var kinds []core.EventKind
			for _, entry := range entries {
				kinds = append(kinds, entry.Kind)
				if entry.Kind == core.EventKindCompactionEnded && strings.Contains(string(entry.Data), "SEGMENT-ONE-TEXT") {
					t.Fatalf("the Checkpoint copies the Segment's Messages: %s", entry.Data)
				}
			}
			want := []core.EventKind{
				core.EventKindSessionCreated, core.EventKindSessionClaimed, core.EventKindMessageCommitted, core.EventKindReplyEnded,
				core.EventKindMessageCommitted, core.EventKindReplyEnded, core.EventKindSegmentClosed, core.EventKindCompactionEnded,
				core.EventKindMessageCommitted,
			}
			if len(kinds) != len(want) {
				t.Fatalf("kinds = %v, want %v", kinds, want)
			}
			for i := range want {
				if kinds[i] != want[i] {
					t.Fatalf("kinds = %v, want %v", kinds, want)
				}
			}
			loaded, err := st.Load(ctx, "seg-1")
			if err != nil {
				t.Fatal(err)
			}
			if loaded.Entries[0].Kind != core.EventKindCompactionEnded || len(loaded.Segments) != 1 || loaded.Segments[0].Kind != core.EventKindSegmentClosed {
				t.Fatalf("Load = facts from %s, %d segment Entries; want the Checkpoint and one segment_closed Entry before it", loaded.Entries[0].Kind, len(loaded.Segments))
			}

			reopened, err := store.Open(ctx, st, "seg-1")
			if err != nil {
				t.Fatal(err)
			}
			var texts []string
			for _, message := range reopened.Messages() {
				texts = append(texts, models.TextOf(message))
			}
			if got := strings.Join(texts, "|"); got != "SEGMENT-ONE-TEXT|reply|two|ok two|three" {
				t.Fatalf("Context = %s", got)
			}
			segments := reopened.Segments()
			if len(segments) != 1 || segments[0].Number != 1 || segments[0].Recap == "" || len(reopened.Tail()) != 3 || reopened.NextSegment() != 2 {
				t.Fatalf("reopened: %d Segments, %d tail Messages, next %d", len(segments), len(reopened.Tail()), reopened.NextSegment())
			}
			if c := reopened.Compactions(); len(c) != 1 || c[0].Segment != 1 {
				t.Fatalf("Compactions = %+v", c)
			}
		})
	}
}

// A second compaction appends a new Segment and leaves the first as it was:
// the bytes of its Messages do not change, and the original Entries stay.
func TestASegmentIsNeverRewrittenByTheNextCompaction(t *testing.T) {
	t.Parallel()
	for name, st := range segmentStores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			writer, err := store.CreateWriter(ctx, st, record.New(record.WithID("seg-2")), "instance-a")
			if err != nil {
				t.Fatal(err)
			}
			rec := writer.Record()
			journaltest.Commit(t, writer, idMessage("u1", "user", "one"))
			journaltest.Commit(t, writer, idMessage("a1", "assistant", "ok one"))
			if _, err := rec.CloseWithoutCheckpoint(rendered(0, "first", "first reply")); err != nil {
				t.Fatal(err)
			}
			if err := rec.CheckpointSegments(core.CompactionWhyOnDemand, []int{1}, nil, nil); err != nil {
				t.Fatal(err)
			}
			journaltest.Commit(t, writer, idMessage("u2", "user", "two"))
			journaltest.Commit(t, writer, idMessage("a2", "assistant", "ok two"))
			journaltest.Commit(t, writer, idMessage("u3", "user", "three"))
			bytesOf := func(r *record.Record) []byte {
				data, _ := json.Marshal(r.Segments()[0].Messages)
				return data
			}
			before := bytesOf(rec)

			if _, err := rec.CloseWithoutCheckpoint(rendered(0, "second", "second reply")); err != nil {
				t.Fatal(err)
			}
			if err := rec.CheckpointSegments(core.CompactionWhyOnDemand, []int{1, 2}, rec.Tail()[2:], nil); err != nil {
				t.Fatal(err)
			}
			if err := writer.Flush(ctx); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, bytesOf(rec)) {
				t.Fatal("Segment 1's Messages changed when Segment 2 was closed")
			}
			reopened, err := store.Open(ctx, st, "seg-2")
			if err != nil {
				t.Fatal(err)
			}
			if got := reopened.Segments(); len(got) != 2 || got[1].Number != 2 || !bytes.Equal(before, bytesOf(reopened)) {
				t.Fatalf("reopened Segments = %+v", got)
			}
			if models.TextOf(reopened.Messages()[len(reopened.Messages())-1]) != "three" || reopened.Len() != 5 {
				t.Fatalf("Context = %d Messages", reopened.Len())
			}
			// The original Entries stay, and the whole log reads to the same Context.
			view, err := store.View(ctx, st, "seg-2")
			if err != nil || view.Len() != reopened.Len() || len(view.Segments()) != 2 {
				t.Fatalf("View = %v, %v", view, err)
			}
			events, err := store.StoredEvents(ctx, st, "seg-2", 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			commits := 0
			for _, event := range events {
				if _, ok := event.(core.MessageCommitted); ok {
					commits++
				}
			}
			if commits != 3 {
				t.Fatalf("the log holds %d user commits, want the 3 original ones", commits)
			}
		})
	}
}

func TestRecordKeepsWhereMessagesWereCommitted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	writer, err := store.CreateWriter(ctx, st, record.New(record.WithID("pos-1")), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	rec := writer.Record()
	events := journaltest.Commit(t, writer, idMessage("u1", "user", "one"))
	journaltest.Commit(t, writer, idMessage("a1", "assistant", "ok one"))
	journaltest.Commit(t, writer, idMessage("u2", "user", "two"))
	position, ok := rec.Position("u1")
	if !ok || position.Number != events[0].Head().Number || position.Time.IsZero() {
		t.Fatalf("Position(u1) = %+v, %v; want the Entry number %d and a time", position, ok, events[0].Head().Number)
	}
	if _, ok := rec.Position("nobody"); ok {
		t.Fatal("Position invented a Message")
	}
	kept := rec.Tail()[2:]
	if _, err := rec.CloseWithoutCheckpoint(rendered(0, "first", "reply")); err != nil {
		t.Fatal(err)
	}
	if err := rec.CheckpointSegments(core.CompactionWhyOnDemand, []int{1}, kept, nil); err != nil {
		t.Fatal(err)
	}
	if err := writer.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := rec.Position("u1"); ok {
		t.Fatal("the index holds a Message from before the Checkpoint that it did not keep")
	}
	again, ok := rec.Position("u2")
	if !ok || again.Number == 0 {
		t.Fatalf("Position(u2) = %+v, %v after the Checkpoint", again, ok)
	}
	reopened, err := store.Open(ctx, st, "pos-1")
	if err != nil {
		t.Fatal(err)
	}
	if loaded, ok := reopened.Position("u2"); !ok || loaded.Number != again.Number || !loaded.Time.Equal(again.Time) {
		t.Fatalf("a load lost the kept tail's position: %+v, %v, want %+v", loaded, ok, again)
	}
	journaltest.Commit(t, writer, idMessage("u3", "user", "three"))
	reopened, err = store.Open(ctx, st, "pos-1")
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := reopened.Position("u3"); !ok || p.Number == 0 {
		t.Fatalf("a load did not index the Messages after the Checkpoint: %+v, %v", p, ok)
	}
}

func TestCheckpointSegmentsRefusesWhatIsNotClosed(t *testing.T) {
	t.Parallel()
	rec := record.New()
	if err := rec.CheckpointSegments(core.CompactionWhyOnDemand, []int{1}, nil, nil); err == nil {
		t.Fatal("CheckpointSegments accepted a Segment that is not closed")
	}
	if _, err := rec.CloseWithoutCheckpoint(rendered(3, "a", "b")); err != nil {
		t.Fatal(err)
	}
	if _, err := rec.CloseWithoutCheckpoint(rendered(3, "a", "b")); err == nil {
		t.Fatal("CloseSegment closed number 3 twice")
	}
	if rec.NextSegment() != 4 {
		t.Fatalf("NextSegment = %d, want 4", rec.NextSegment())
	}
}

// Checkpoint, which replaces the Context with the Messages it is given, leaves
// no Segments in it.
func TestCheckpointWithMessagesLeavesNoSegments(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	writer, err := store.CreateWriter(ctx, st, record.New(record.WithID("seg-3")), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	rec := writer.Record()
	journaltest.Commit(t, writer, idMessage("u1", "user", "one"))
	if _, err := rec.CloseWithoutCheckpoint(rendered(0, "first", "reply")); err != nil {
		t.Fatal(err)
	}
	if err := rec.CheckpointSegments(core.CompactionWhyOnDemand, []int{1}, nil, nil); err != nil {
		t.Fatal(err)
	}
	rec.Checkpoint(core.CompactionWhyOnDemand, []models.Message{models.UserMessage("summary")}, nil)
	if err := writer.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	reopened, err := store.Open(ctx, st, "seg-3")
	if err != nil || len(reopened.Segments()) != 0 || reopened.Len() != 1 || reopened.NextSegment() != 2 {
		t.Fatalf("reopened: %d Segments, %d Messages, next %d, %v", len(reopened.Segments()), reopened.Len(), reopened.NextSegment(), err)
	}
}

// A Checkpoint lists each Segment once, in the order they were closed, and
// only Segments that are closed. A refused call changes nothing.
func TestCheckpointSegmentsRefusesDuplicateOutOfOrderAndUnclosed(t *testing.T) {
	t.Parallel()
	rec := record.New()
	for _, number := range []int{1, 2} {
		if _, err := rec.CloseWithoutCheckpoint(rendered(number, "a", "b")); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name    string
		numbers []int
		want    string
	}{
		{"duplicate", []int{1, 1}, "twice"},
		{"out of order", []int{2, 1}, "ascending"},
		{"never closed", []int{1, 2, 3}, "not closed"},
	}
	for _, c := range cases {
		err := rec.CheckpointSegments(core.CompactionWhyOnDemand, c.numbers, nil, nil)
		if err == nil || !strings.Contains(err.Error(), c.want) || !models.IsCode(err, models.CodeInvalidArgument) {
			t.Fatalf("%s: CheckpointSegments(%v) = %v, want invalid_argument naming %q", c.name, c.numbers, err, c.want)
		}
		if len(rec.Segments()) != 0 || rec.Len() != 0 {
			t.Fatalf("%s: the refused call changed the Context", c.name)
		}
	}
	if err := rec.CheckpointSegments(core.CompactionWhyOnDemand, []int{1, 2}, nil, nil); err != nil {
		t.Fatalf("a valid list was refused: %v", err)
	}
}

// CloseSegment writes the Segment and the Checkpoint that lists it as
// neighbouring Entries of one batch, so nothing stored holds the one without
// the other.
func TestCloseSegmentWritesBothTogether(t *testing.T) {
	t.Parallel()
	for name, st := range segmentStores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			writer, err := store.CreateWriter(ctx, st, record.New(record.WithID("seg-both")), "instance-a")
			if err != nil {
				t.Fatal(err)
			}
			rec := writer.Record()
			for _, message := range []models.Message{idMessage("u1", "user", "one"), idMessage("a1", "assistant", "ok one"), idMessage("u2", "user", "two")} {
				journaltest.Commit(t, writer, message)
			}
			closed, err := rec.CloseSegment(core.CompactionWhyOnDemand, rendered(0, "one", "ok one"), rec.Tail()[2:], nil)
			if err != nil || closed.Number != 1 || closed.Rendered != 2 {
				t.Fatalf("CloseSegment = %+v, %v", closed, err)
			}
			if got := rec.Segments(); len(got) != 1 || got[0].Number != 1 || rec.Len() != 3 {
				t.Fatalf("Context = %d Segments, %d Messages; want 1 and 3", len(got), rec.Len())
			}
			if err := writer.Flush(ctx); err != nil {
				t.Fatal(err)
			}
			entries, err := st.Log(ctx, "seg-both", 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			for i, entry := range entries {
				if entry.Kind != core.EventKindSegmentClosed {
					continue
				}
				if i+1 >= len(entries) || entries[i+1].Kind != core.EventKindCompactionEnded || entries[i+1].Seq != entry.Seq+1 {
					t.Fatal("segment_closed is not followed by the Checkpoint that lists it")
				}
				return
			}
			t.Fatal("no segment_closed Entry was written")
		})
	}
}
