package store_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// epochSummary is fileSummary of the Record's life that epoch names.
func epochSummary(epoch string, seq uint64) record.Header {
	header := fileSummary(seq)
	header.Epoch = epoch
	return header
}

// Two processes on one directory: one deletes the Record and creates it again
// as a single, longer write, and the other, whose head cache still says the
// old head, must be refused instead of writing a position twice.
func TestFileStoreRefusesAPositionAnotherRecordHolds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	a, b := openDir(t, dir), openDir(t, dir)
	first := []record.Entry{
		fileEntry(1, core.EventKindSessionCreated),
		fileEntry(2, core.EventKindMessageCommitted),
		fileEntry(3, core.EventKindMessageCommitted),
	}
	if err := a.Create(ctx, "r", first, epochSummary("e1", 3)); err != nil {
		t.Fatal(err)
	}
	if err := b.Delete(ctx, "r"); err != nil {
		t.Fatal(err)
	}
	second := append(append([]record.Entry(nil), first...), fileEntry(4, core.EventKindMessageCommitted))
	if err := b.Create(ctx, "r", second, epochSummary("e2", 4)); err != nil {
		t.Fatal(err)
	}
	err := a.Append(ctx, "r", 3, []record.Entry{fileEntry(4, core.EventKindMessageCommitted)}, epochSummary("e1", 4))
	if !errors.Is(err, record.ErrNotFound) {
		t.Fatalf("an Append of the deleted Record = %v, want ErrNotFound", err)
	}
	entries, err := os.ReadDir(dir + "/r")
	if err != nil || len(entries) != 1 {
		t.Fatalf("the Record's directory holds %d files (%v), want 1", len(entries), err)
	}
}

// A writer is held between the epoch check and the write of its batch while another
// process deletes the Record and creates it again under the same ID, with the
// same length. The old writer's batch must not land in the new Record: its
// link finds no directory of its own epoch.
func TestFileStoreWriterHeldAfterItsCheckCannotWriteARecordCreatedAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	a, b := openDir(t, dir), openDir(t, dir)
	first := []record.Entry{fileEntry(1, core.EventKindSessionCreated), fileEntry(2, core.EventKindMessageCommitted)}
	if err := a.Create(ctx, "r", first, epochSummary("e1", 2)); err != nil {
		t.Fatal(err)
	}

	recreated := false
	store.SetBeforeWrite(a, func() {
		if recreated {
			return
		}
		recreated = true
		if err := b.Delete(ctx, "r"); err != nil {
			t.Error(err)
			return
		}
		if err := b.Create(ctx, "r", first, epochSummary("e2", 2)); err != nil {
			t.Error(err)
		}
	})
	err := a.Append(ctx, "r", 2, []record.Entry{fileEntry(3, core.EventKindMessageCommitted)}, epochSummary("e1", 3))
	if !errors.Is(err, record.ErrNotFound) {
		t.Fatalf("an Append held across a delete and create = %v, want ErrNotFound", err)
	}
	entries, err := b.Log(ctx, "r", 0, 0)
	if err != nil || len(entries) != 2 {
		t.Fatalf("the new Record holds %d Entries (%v), want 2", len(entries), err)
	}
	loaded, err := b.Load(ctx, "r")
	if err != nil || loaded.Header.Epoch != "e2" || loaded.Seq != 2 {
		t.Fatalf("the new Record = %+v (%v), want epoch e2 at head 2", loaded.Header, err)
	}
}
