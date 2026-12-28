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
	return record.Header{Epoch: epoch, Info: record.Info{ID: "r", CreatedAt: at, UpdatedAt: at, Metadata: map[string]string{"title": "r"}}}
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

// listed lists the one Record and fails the test unless it has messages
// Messages. It then changes the page, which must not reach a later listing.
func listed(t *testing.T, st *store.FileStore, messages int) {
	t.Helper()
	page, err := st.List(context.Background(), store.ListQuery{})
	if err != nil || len(page.Infos) != 1 || page.Infos[0].Messages != messages || page.Infos[0].Metadata["title"] != "r" {
		t.Fatalf("the list holds %+v (%v), want one Record of %d Messages", page.Infos, err, messages)
	}
	page.Infos[0].Metadata["title"] = "changed by the caller"
}

// closeWrites closes both files of the Record to reading.
func closeWrites(t *testing.T, dir string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "r", "*", "*.json"))
	if err != nil || len(files) != 2 {
		t.Fatalf("the Record has the files %v (%v), want 2", files, err)
	}
	for _, file := range files {
		if err := os.Chmod(file, 0); err != nil {
			t.Fatal(err)
		}
	}
}

// A listing reads a Record again only once it was written: it answers with every
// file of the Record closed.
func TestFileStoreListsWithoutReadingAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir, writer, reader := lookStores(t)
	listed(t, reader, 0)
	closeWrites(t, dir)
	listed(t, reader, 0)
	listed(t, writer, 0)

	header := lookHeader("e1")
	header.Info.Messages = 7
	if err := writer.Append(ctx, "r", 4, lookEntries(5, 6), header); err != nil {
		t.Fatal(err)
	}
	listed(t, writer, 7)
	listed(t, reader, 7)
	if err := writer.Delete(ctx, "r"); err != nil {
		t.Fatal(err)
	}
	// The new Record ends where the old one did, in a write that begins where
	// the old one's last did, so only its epoch tells them apart.
	header = lookHeader("e2")
	if err := writer.Create(ctx, "r", lookEntries(1, 4), header); err != nil {
		t.Fatal(err)
	}
	header.Info.Messages = 9
	if err := writer.Append(ctx, "r", 4, lookEntries(5, 6), header); err != nil {
		t.Fatal(err)
	}
	listed(t, reader, 9)
}

// A Log between two listings leaves the second one nothing to read, wherever
// the Log begins and whether or not it reaches the end.
func TestFileStoreListsWithoutReadingAgainAfterALog(t *testing.T) {
	t.Parallel()
	for name, log := range map[string]struct {
		after uint64
		limit int
		want  int
	}{
		"whole":        {after: 0, want: 4},
		"last write":   {after: 2, want: 2},
		"past the end": {after: 9, want: 0},
		"truncated":    {after: 0, limit: 1, want: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, _, reader := lookStores(t)
			listed(t, reader, 0)
			entries, err := reader.Log(context.Background(), "r", log.after, log.limit)
			if err != nil || len(entries) != log.want {
				t.Fatalf("the Log holds %d Entries (%v), want %d", len(entries), err, log.want)
			}
			closeWrites(t, dir)
			listed(t, reader, 0)
		})
	}
}

// A listing forgets the Records that another process deleted, so a process that
// only lists does not hold one for every Record there ever was.
func TestFileStoreListForgetsWhatAnotherProcessDeleted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, writer, reader := lookStores(t)
	if err := writer.Create(ctx, "gone", lookEntries(1, 2), lookHeader("e2")); err != nil {
		t.Fatal(err)
	}
	if page, err := reader.List(ctx, store.ListQuery{}); err != nil || len(page.Infos) != 2 {
		t.Fatalf("the list holds %+v (%v), want 2 Records", page.Infos, err)
	}
	if err := writer.Delete(ctx, "gone"); err != nil {
		t.Fatal(err)
	}
	listed(t, reader, 0)
	if heads := store.CachedHeads(reader); heads != 1 {
		t.Fatalf("the store remembers %d Records, want the 1 that is left", heads)
	}
	if err := writer.Delete(ctx, "r"); err != nil {
		t.Fatal(err)
	}
	if page, err := reader.List(ctx, store.ListQuery{}); err != nil || len(page.Infos) != 0 {
		t.Fatalf("the list holds %+v (%v) after the Record is gone", page.Infos, err)
	}
	if heads := store.CachedHeads(reader); heads != 0 {
		t.Fatalf("the store remembers %d Records, want none", heads)
	}
}
