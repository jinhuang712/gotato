package store_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/journaltest"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/store"
)

// touchDir makes a leftover directory of the given age.
func touchDir(t *testing.T, path string, age time.Duration) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(path, "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	backdate(t, path, age)
}

// touchFile makes a leftover file of the given age.
func touchFile(t *testing.T, path string, age time.Duration) {
	t.Helper()
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	backdate(t, path, age)
}

// backdate sets the modification and access time of path to age ago.
func backdate(t *testing.T, path string, age time.Duration) {
	t.Helper()
	at := time.Now().Add(-age)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// A store opened on a directory removes the crash leftovers a day old or
// older, and keeps a young leftover (a live writer's) and every Record.
func TestFileStoreSweepsOldLeftoversAtOpen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	first, err := store.NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Create(ctx, "r", []record.Entry{fileEntry(1, core.EventKindSessionCreated)}, fileSummary(1)); err != nil {
		t.Fatal(err)
	}
	old := 48 * time.Hour
	oldCreating := filepath.Join(dir, ".creating-old")
	oldDeleted := filepath.Join(dir, ".deleted-r-old")
	youngCreating := filepath.Join(dir, ".creating-young")
	youngDeleted := filepath.Join(dir, ".deleted-r-young")
	oldTmp := filepath.Join(dir, ".instances", ".tmp-old")
	youngTmp := filepath.Join(dir, ".instances", ".tmp-young")
	if err := os.MkdirAll(filepath.Join(dir, ".instances"), 0o755); err != nil {
		t.Fatal(err)
	}
	touchDir(t, oldCreating, old)
	touchDir(t, oldDeleted, old)
	touchDir(t, youngCreating, time.Minute)
	touchDir(t, youngDeleted, time.Minute)
	touchFile(t, oldTmp, old)
	touchFile(t, youngTmp, time.Minute)

	// A second store on the same directory, as another process would open it.
	second, err := store.NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{oldCreating, oldDeleted, oldTmp} {
		if exists(p) {
			t.Errorf("%s survived the sweep", p)
		}
	}
	for _, p := range []string{youngCreating, youngDeleted, youngTmp} {
		if !exists(p) {
			t.Errorf("%s is young and must stay", p)
		}
	}
	// Both stores still work on the one directory.
	for _, s := range []*store.FileStore{first, second} {
		if _, err := s.Load(ctx, "r"); err != nil {
			t.Fatalf("Load after the sweep: %v", err)
		}
	}
	if err := second.Append(ctx, "r", 1, []record.Entry{fileEntry(2, core.EventKindMessageCommitted)}, fileSummary(2)); err != nil {
		t.Fatal(err)
	}
	if err := first.Delete(ctx, "r"); err != nil {
		t.Fatal(err)
	}
}

// A write's temporary file inside a Record's directory is swept when the
// directory is read, if it is old; a Record's batch files are never touched.
func TestFileStoreSweepsOldTempFilesOfARecord(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Create(ctx, "r", []record.Entry{fileEntry(1, core.EventKindSessionCreated)}, fileSummary(1)); err != nil {
		t.Fatal(err)
	}
	epochs, err := os.ReadDir(filepath.Join(dir, "r"))
	if err != nil || len(epochs) != 1 {
		t.Fatalf("epoch directories = %v, %v", epochs, err)
	}
	epoch := filepath.Join(dir, "r", epochs[0].Name())
	oldTmp := filepath.Join(epoch, ".tmp-old")
	youngTmp := filepath.Join(epoch, ".tmp-young")
	touchFile(t, oldTmp, 48*time.Hour)
	touchFile(t, youngTmp, time.Minute)

	other, err := store.NewFileStore(dir) // another process, with a cold cache
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := other.Load(ctx, "r")
	if err != nil || loaded.Seq != 1 {
		t.Fatalf("Load = head %d, %v", loaded.Seq, err)
	}
	if exists(oldTmp) {
		t.Error("an old temporary file survived a read of its Record")
	}
	if !exists(youngTmp) {
		t.Error("a young temporary file was removed")
	}
	if !exists(filepath.Join(epoch, "00000000000000000001.json")) {
		t.Error("a batch file was removed")
	}
}

func TestFileStoreIgnoresUnlinkedTempFiles(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	writer, err := store.CreateWriter(ctx, st, record.New(record.WithID("r1")), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	// A crash between writing a temporary file and linking it leaves this.
	if err := os.WriteFile(filepath.Join(dir, "r1", ".tmp-12345"), []byte("{torn"), 0o600); err != nil {
		t.Fatal(err)
	}
	journaltest.Commit(t, writer, models.UserMessage("hi"))
	reopened, err := store.Open(ctx, st, "r1")
	if err != nil || reopened.Len() != 1 {
		t.Fatalf("Open = %v, %v", reopened, err)
	}
}
