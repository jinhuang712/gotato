package compaction_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/store"
)

// A fork reads the Segments it inherited from its parent's log.
func TestAForkReadsItsInheritedSegmentsFromItsParent(t *testing.T) {
	t.Parallel()
	f := segmentsFixture(t, 3, nil)
	_, total := sizes(f.rec.Segments())
	mustMerge(t, f.rec, mergeConfig{BudgetTokens: total - 10})
	child := record.Fork(f.reload(), record.WithID("child"))
	tool := toolOf(t, f, child, 0)
	for n := 1; n <= 3; n++ {
		if out, err := readSegment(t, tool, fmt.Sprintf(`{"segment":%d}`, n)); err != nil || !strings.Contains(out, fmt.Sprintf("question %d:", n)) {
			t.Errorf("segment %d in the fork: %v", n, err)
		}
	}
}

// prunedLog is a store whose log lost its first Entries.
type prunedLog struct {
	store.Records

	through uint64
}

func (p prunedLog) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	entries, err := p.Records.Log(ctx, id, after, limit)
	var kept []record.Entry
	for _, entry := range entries {
		if entry.Seq > p.through {
			kept = append(kept, entry)
		}
	}
	return kept, err
}

// When the team has pruned the Entries a Segment covers, read_segment says so.
func TestReadSegmentSaysWhenTheEntriesWerePruned(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	threeRuns(f)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{})
	segment := f.rec.Segments()[0]
	for _, tc := range []struct {
		name    string
		through uint64
		want    string
	}{
		{"all of it", segment.Source.ToNumber, "were removed from the Record"},
		{"the start of it", segment.Source.FromNumber + 2, "Some of this segment's messages were removed"},
	} {
		tool := segmentToolOf(f.rec, prunedLog{f.store, tc.through}, 0)
		out, err := readSegment(t, tool, `{"segment":1}`)
		if err != nil || !strings.Contains(out, tc.want) {
			t.Errorf("%s: %v\n%s", tc.name, err, out)
		}
	}
	// A Segment that never recorded where its Messages are reads the same.
	bare := record.New(record.WithID("bare"))
	closed, err := bare.CloseSegment(core.CompactionWhyOnDemand, core.Segment{Messages: []models.Message{models.UserMessage("x")}}, nil, nil)
	if err != nil || closed.Number != 1 {
		t.Fatal(err)
	}
	out, err := readSegment(t, segmentToolOf(bare, f.store, 0), `{"segment":1}`)
	if err != nil || !strings.Contains(out, "were removed from the Record") {
		t.Errorf("a Segment with no range: %v\n%s", err, out)
	}
}

func commitTexts(t *testing.T, w *store.Writer, run string, texts ...string) {
	t.Helper()
	ctx := context.Background()
	for i, text := range texts {
		m := models.UserMessage(text)
		if i%2 == 1 {
			m = models.AssistantMessage(text)
			m.StopReason = models.StopReasonEndTurn
		}
		m.RunID = models.RunID(run)
		m.ID = models.MessageID(run + "-" + string(rune('a'+i)))
		if err := w.Append(m); err != nil {
			t.Fatal(err)
		}
		h := core.Header{Time: time.Date(2026, 10, 19, 10, i, 0, 0, time.UTC), RunID: m.RunID}
		if _, err := w.Write(ctx, []core.Event{core.MessageCommitted{Header: h, Message: m, Source: core.MessageSourcePrompt}}); err != nil {
			t.Fatal(err)
		}
	}
}

func readSegmentOf(t *testing.T, rcd *record.Record, st store.Records, segment int) string {
	t.Helper()
	ctx := context.Background()
	res, err := segmentToolOf(rcd, st, 0).Execute(ctx, models.ToolUse{Arguments: []byte(`{"segment":` + string(rune('0'+segment)) + `}`)}, nil)
	var out strings.Builder
	for _, p := range res.Content {
		out.WriteString(p.Text)
	}
	if err != nil {
		out.WriteString(err.Error())
	}
	return out.String()
}

// A Segment a fork inherits is read from its parent's log. When the parent is
// deleted and another Session takes the ID, the read finds the Messages
// removed, not the other Session's Messages; a fork of the fork is the same.
func TestInheritedSegmentOfARecreatedParentIsNotRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	parent := record.New(record.WithID("shared-id"))
	w, err := store.CreateWriter(ctx, st, parent, "a")
	if err != nil {
		t.Fatal(err)
	}
	commitTexts(t, w, "r1", "q1 original", "a1 original", "q2 original", "a2 original")
	if _, err := compaction.Compact(ctx, parent, compaction.Compactor{}, compaction.CompactConfig{KeepMessages: 1}); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	view, err := store.View(ctx, st, "shared-id")
	if err != nil || len(view.Segments()) == 0 {
		t.Fatalf("view: %v segments=%d", err, len(view.Segments()))
	}
	child := record.Fork(view, record.WithID("child"))
	cw, err := store.CreateWriter(ctx, st, child, "a")
	if err != nil {
		t.Fatal(err)
	}
	if err := cw.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	grandchild := record.Fork(child, record.WithID("grandchild"))
	seg := child.Segments()[0].Number
	if out := readSegmentOf(t, grandchild, st, seg); !strings.Contains(out, "q1 original") {
		t.Fatalf("before the delete the grandchild should read the original:\n%s", out)
	}

	if err := st.Delete(ctx, "shared-id"); err != nil {
		t.Fatal(err)
	}
	w2, err := store.CreateWriter(ctx, st, record.New(record.WithID("shared-id")), "a")
	if err != nil {
		t.Fatal(err)
	}
	commitTexts(t, w2, "x1", "SECRET-OF-ANOTHER-TENANT", "reply", "more secret", "reply")
	if err := w2.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	for name, rcd := range map[string]*record.Record{"child": child, "grandchild": grandchild} {
		out := readSegmentOf(t, rcd, st, seg)
		if strings.Contains(out, "SECRET-OF-ANOTHER-TENANT") {
			t.Fatalf("%s read another Session's Messages through a stale parent reference:\n%s", name, out)
		}
		if !strings.Contains(out, "were removed from the Record") {
			t.Fatalf("%s: want the removed notice, got:\n%s", name, out)
		}
	}
}
