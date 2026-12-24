package compaction_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// spilledNeedle is a line that only the full text of the closed result holds.
const spilledNeedle = "NEEDLE-77 is far down the log"

// closedSpill is a Session whose one Segment closed over a spilled result.
func closedSpill(t *testing.T) *spillFixture {
	t.Helper()
	f := newSpillFixture(t, "spilled")
	f.call("c1", bigBody(3*compaction.DefaultPageBytes)+spilledNeedle+"\n")
	f.call("c2", "short")
	mustCompact(t, f.writer.Record(), compaction.Compactor{}, compaction.CompactConfig{KeepMessages: 2})
	return f
}

// withoutBodies is a log that a team pruned of the bodies of spilled results.
type withoutBodies struct{ compaction.EntryLog }

func (l withoutBodies) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	if limit == 1 {
		return nil, nil
	}
	return l.EntryLog.Log(ctx, id, after, limit)
}

// unlisted is an Originals that says nothing of its Segments, as the interface
// allows.
type unlisted struct{ compaction.Originals }

// A search looks through the full text of a result the Context showed a preview
// of, wherever it is kept, and says so when that text is gone.
func TestASearchLooksThroughASpilledResult(t *testing.T) {
	t.Parallel()
	f := closedSpill(t)
	if err := f.writer.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	stored, err := store.View(t.Context(), f.store, "spilled")
	if err != nil {
		t.Fatal(err)
	}
	live, fork := f.writer.Record(), record.Fork(stored, record.WithID("fork"))
	const found, gone = "result:c1: " + spilledNeedle, "could not be searched"
	for name, tc := range map[string]struct {
		originals compaction.Originals
		arguments string
		want      string
	}{
		"every Segment":     {compaction.OriginalsOf(live, f.store), `{"find":"needle-77"}`, found},
		"one Segment":       {compaction.OriginalsOf(live, f.store), `{"find":"needle-77","segment":1}`, found},
		"in a fork":         {compaction.OriginalsOf(fork, f.store), `{"find":"needle-77"}`, found},
		"by its ref":        {unlisted{compaction.OriginalsOf(live, f.store)}, `{"find":"needle-77","segment":1}`, found},
		"the text is gone":  {compaction.OriginalsOf(stored, withoutBodies{f.store}), `{"find":"needle-77"}`, gone},
		"its preview stays": {compaction.OriginalsOf(stored, withoutBodies{f.store}), `{"find":"row-0000001,"}`, "result:c1: row-0000001,"},
	} {
		got, err := readSegment(t, compaction.SegmentTool(compaction.ReadBack{Originals: tc.originals}), tc.arguments)
		if err != nil || !strings.Contains(got, tc.want) {
			t.Errorf("%s: the search gives %q, %v, want %q", name, got, err, tc.want)
		}
	}
}

// A search of every Segment needs to know which there are: without them it has
// looked nowhere, and asks for one.
func TestASearchAsksForASegmentWhenNoneAreListed(t *testing.T) {
	t.Parallel()
	f := closedSpill(t)
	tool := compaction.SegmentTool(compaction.ReadBack{Originals: unlisted{compaction.OriginalsOf(f.writer.Record(), f.store)}})
	if got, err := readSegment(t, tool, `{"find":"needle-77"}`); err == nil || !strings.Contains(err.Error(), "name a segment to search") {
		t.Errorf("the search gives %q, %v, want it to ask for a segment", got, err)
	}
}

// A spilled result is read back as the Tool returned it: how it ended and its
// Parts that are no text are those of its Message.
func TestASpilledResultIsReadBackAsItWas(t *testing.T) {
	t.Parallel()
	st := store.NewMemoryStore()
	holder := spilledHolder()
	holder.ToolResult.Status = models.ToolResultStatusFailed
	holder.Parts = []models.ContentPart{
		{Kind: models.ContentKindText, Text: "THE PREVIEW"},
		{Kind: models.ContentKindImage, MIMEType: "image/png", Data: []byte("png")},
	}
	spillRecord(t, st, spill{id: "one", body: "THE BODY", holder: &holder, padTo: 5})
	rec, err := store.Open(t.Context(), st, "one")
	if err != nil {
		t.Fatal(err)
	}
	got, err := compaction.OriginalsOf(rec, st).Ref(t.Context(), ref.Result("call-1"))
	if err != nil {
		t.Fatal(err)
	}
	if got.ToolResult.Status != models.ToolResultStatusFailed || got.ToolResult.Spilled != nil {
		t.Errorf("the result read back = %+v, want a failed one that is whole", got.ToolResult)
	}
	if len(got.Parts) != 2 || got.Parts[0].Text != "THE BODY" || got.Parts[1].Kind != models.ContentKindImage {
		t.Errorf("its Parts = %+v, want its text and its image", got.Parts)
	}
	if kept := rec.Messages()[0]; kept.ToolResult.Spilled == nil || kept.Parts[0].Text != "THE PREVIEW" {
		t.Errorf("reading it changed the Context: %+v", kept)
	}
}
