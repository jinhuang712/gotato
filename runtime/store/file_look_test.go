package store_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// lookStores opens two handles on one directory, as two processes would, with
// the Record "r" of two writes made through the first.
func lookStores(t *testing.T) (dir string, writer, reader *store.FileStore) {
	t.Helper()
	dir = t.TempDir()
	open := func() *store.FileStore {
		st, err := store.NewFileStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	writer, reader = open(), open()
	if err := writer.Create(context.Background(), "r", lookEntries(1, 2), lookHeader("e1")); err != nil {
		t.Fatal(err)
	}
	appendLook(t, writer, 2, "e1")
	return dir, writer, reader
}

// lookEntries are the Entries from position from to position to.
func lookEntries(from, to uint64) []record.Entry {
	var out []record.Entry
	for seq := from; seq <= to; seq++ {
		kind := core.EventKindMessageCommitted
		if seq == 1 {
			kind = core.EventKindSessionCreated
		}
		out = append(out, record.Entry{Seq: seq, Kind: kind, Layer: record.LayerFact, Data: []byte(`{}`)})
	}
	return out
}

func lookHeader(epoch string) record.Header {
	at := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	return record.Header{Epoch: epoch, Info: record.Info{ID: "r", CreatedAt: at, UpdatedAt: at}}
}

// appendLook writes two Entries after a position.
func appendLook(t *testing.T, st *store.FileStore, after uint64, epoch string) {
	t.Helper()
	if err := st.Append(context.Background(), "r", after, lookEntries(after+1, after+2), lookHeader(epoch)); err != nil {
		t.Fatal(err)
	}
}

// look reads what follows a position and fails the test unless it is want
// Entries.
func look(t *testing.T, st *store.FileStore, after uint64, want int) {
	t.Helper()
	entries, err := st.Log(context.Background(), "r", after, 0)
	if err != nil || len(entries) != want {
		t.Fatalf("a look after %d found %d Entries (%v), want %d", after, len(entries), err, want)
	}
}

// A second look past the end of a Record lists no directory, so its cost does
// not grow with the Record: it answers with the directory closed to listing.
func TestFileStoreLooksPastTheEndWithoutAList(t *testing.T) {
	t.Parallel()
	dir, _, reader := lookStores(t)
	look(t, reader, 4, 0)
	epochs, err := os.ReadDir(filepath.Join(dir, "r"))
	if err != nil || len(epochs) != 1 {
		t.Fatalf("the Record has %d epoch directories (%v), want 1", len(epochs), err)
	}
	closed := filepath.Join(dir, "r", epochs[0].Name())
	if err := os.Chmod(closed, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o700) })
	look(t, reader, 4, 0)
}

// A look past the end another process moved, or of a Record it deleted or
// created again, answers from what is stored now.
func TestFileStoreLookSeesAnotherProcess(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, writer, reader := lookStores(t)
	look(t, reader, 4, 0)
	appendLook(t, writer, 4, "e1")
	look(t, reader, 4, 2)
	look(t, reader, 6, 0)
	if err := writer.Delete(ctx, "r"); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Log(ctx, "r", 6, 0); !errors.Is(err, record.ErrNotFound) {
		t.Fatalf("a look at a deleted Record = %v, want ErrNotFound", err)
	}
	if err := writer.Create(ctx, "r", lookEntries(1, 8), lookHeader("e2")); err != nil {
		t.Fatal(err)
	}
	look(t, reader, 6, 2)
}
