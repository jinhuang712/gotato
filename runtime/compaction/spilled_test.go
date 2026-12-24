package compaction_test

import (
	"context"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/store"
)

// spill is a Record that spillRecord stores: named id, whose log holds a
// tool_result_spilled Entry with body at position padTo. holder, when not nil,
// is the Message the Record starts with (it carries the reference).
type spill struct {
	id, body string
	holder   *models.Message
	padTo    uint64
}

// spillRecord stores the Record sp describes.
func spillRecord(t *testing.T, st store.Records, sp spill) {
	t.Helper()
	id, body, holder, padTo := sp.id, sp.body, sp.holder, sp.padTo
	ctx := context.Background()
	options := []record.Option{record.WithID(id)}
	if holder != nil {
		options = append(options, record.WithMessages(*holder))
	}
	w, err := store.CreateWriter(ctx, st, record.New(options...), "i1", store.WithIdle())
	if err != nil {
		t.Fatal(err)
	}
	for w.Record().Head()+1 < padTo {
		if _, err := w.Write(ctx, []core.Event{core.MetadataChanged{Header: core.NewHeader(models.SessionID(id), "", 0), Key: "k", Value: "v"}}); err != nil {
			t.Fatal(err)
		}
	}
	spilled := core.ToolResultSpilled{
		Header: core.NewHeader(models.SessionID(id), "", 0), CallID: "call-1", ToolID: "t", Bytes: len(body), Body: body,
	}
	if _, err := w.Write(ctx, []core.Event{spilled}); err != nil {
		t.Fatal(err)
	}
}

func spilledHolder() models.Message {
	return models.Message{ID: "m1", Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: "call-1", Spilled: &models.SpilledResult{Seq: 5, Bytes: 10}}}
}

// A fork reads a spilled body from its parent's log. When the parent is deleted
// and another Record takes its ID, the fork gets "pruned", not that Record's
// Entry at the same position.
func TestForkSpilledBodyOfARecreatedParentIsPruned(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	message := spilledHolder()
	spillRecord(t, st, spill{id: "parent", body: "ORIGINAL BODY", holder: &message, padTo: 5})
	parent, err := store.Open(ctx, st, "parent")
	if err != nil {
		t.Fatal(err)
	}
	fork := record.Fork(parent, record.WithID("fork"))
	ref := *fork.Messages()[0].ToolResult.Spilled
	if ref.SessionID != "parent" || ref.Seq != 5 || ref.RecordEpoch == "" {
		t.Fatalf("fork reference = %+v, want Seq 5 of the parent with its epoch", ref)
	}
	if body, pruned, err := compaction.SpilledBody(ctx, fork, st, ref); err != nil || pruned || body != "ORIGINAL BODY" {
		t.Fatalf("before the delete: body %q pruned %v err %v", body, pruned, err)
	}
	if err := st.Delete(ctx, "parent"); err != nil {
		t.Fatal(err)
	}
	if _, pruned, err := compaction.SpilledBody(ctx, fork, st, ref); err != nil || !pruned {
		t.Fatalf("parent gone: pruned %v err %v, want pruned", pruned, err)
	}
	spillRecord(t, st, spill{id: "parent", body: "SECRET BODY of an unrelated Session", padTo: 5})
	body, pruned, err := compaction.SpilledBody(ctx, fork, st, ref)
	if err != nil {
		t.Fatal(err)
	}
	if !pruned {
		t.Fatalf("the fork read %q from a Record that is not its parent; want pruned", body)
	}
}

// A fork of a fork keeps the epoch of the Record that holds the body, not its
// parent's.
func TestForkOfForkSpilledBodyKeepsTheSourceEpoch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	message := spilledHolder()
	spillRecord(t, st, spill{id: "root", body: "ORIGINAL BODY", holder: &message, padTo: 5})
	root, err := store.Open(ctx, st, "root")
	if err != nil {
		t.Fatal(err)
	}
	middle := record.Fork(root, record.WithID("middle"))
	if _, err := store.CreateWriter(ctx, st, middle, "i1", store.WithIdle()); err != nil {
		t.Fatal(err)
	}
	leaf := record.Fork(middle, record.WithID("leaf"))
	ref := *leaf.Messages()[0].ToolResult.Spilled
	if ref.SessionID != "root" || ref.RecordEpoch != root.RecordEpoch() {
		t.Fatalf("leaf reference = %+v, want the root with its epoch %q", ref, root.RecordEpoch())
	}
	if body, pruned, err := compaction.SpilledBody(ctx, leaf, st, ref); err != nil || pruned || body != "ORIGINAL BODY" {
		t.Fatalf("body %q pruned %v err %v", body, pruned, err)
	}
	if err := st.Delete(ctx, "root"); err != nil {
		t.Fatal(err)
	}
	spillRecord(t, st, spill{id: "root", body: "SECRET", padTo: 5})
	if body, pruned, err := compaction.SpilledBody(ctx, leaf, st, ref); err != nil || !pruned {
		t.Fatalf("recreated root: body %q pruned %v err %v, want pruned", body, pruned, err)
	}
}

// A Document names the Record whose log holds the body of a spilled result, so
// the Record made of it does not take an Entry of its own for that body, even
// under the same ID.
func TestSpilledBodyOfADocumentIsNotReadFromTheNewLog(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	from := store.NewMemoryStore()
	message := spilledHolder()
	spillRecord(t, from, spill{id: "kept", body: "ORIGINAL BODY", holder: &message, padTo: 5})
	source, err := store.Open(ctx, from, "kept")
	if err != nil {
		t.Fatal(err)
	}
	rec, err := record.FromDocument(source.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	ref := *rec.Messages()[0].ToolResult.Spilled
	other := store.NewMemoryStore()
	spillRecord(t, other, spill{id: "kept", body: "ANOTHER BODY", padTo: 5})
	if body, pruned, err := compaction.SpilledBody(ctx, rec, other, ref); err != nil || !pruned {
		t.Errorf("from another log: body %q pruned %v err %v, want pruned", body, pruned, err)
	}
	if body, pruned, err := compaction.SpilledBody(ctx, rec, from, ref); err != nil || pruned || body != "ORIGINAL BODY" {
		t.Errorf("from the log it was made from: body %q pruned %v err %v", body, pruned, err)
	}
}
