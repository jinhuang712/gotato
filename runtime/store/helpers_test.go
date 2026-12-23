package store_test

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// fakeClock is a clock a test moves by hand, for a store that times rows.
type fakeClock struct {
	mu sync.Mutex
	at time.Duration
}

var fakeStart = time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC)

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return fakeStart.Add(c.at)
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at += d
}

func fileEntry(seq uint64, kind core.EventKind) record.Entry {
	return record.Entry{Seq: seq, Kind: kind, Layer: record.LayerFact, Data: []byte(`{}`)}
}

// fileSummary is the Header of a write that leaves Record "r" at seq: its
// Info.Messages names the position.
func fileSummary(seq uint64) record.Header {
	at := time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC)
	return record.Header{Epoch: "e1", Info: record.Info{ID: "r", CreatedAt: at, UpdatedAt: at, Messages: int(seq)}}
}

// countingRecords counts the Loads and Logs that reach the Records it wraps.
type countingRecords struct {
	store.Records

	mu          sync.Mutex
	loads, logs int
}

func (c *countingRecords) Load(ctx context.Context, id string) (record.Loaded, error) {
	c.mu.Lock()
	c.loads++
	c.mu.Unlock()
	return c.Records.Load(ctx, id)
}

func (c *countingRecords) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	c.mu.Lock()
	c.logs++
	c.mu.Unlock()
	return c.Records.Log(ctx, id, after, limit)
}

func (c *countingRecords) counts() (loads, logs int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.loads, c.logs
}

// openDir is a FileStore of its own on dir, as another process has.
func openDir(t *testing.T, dir string) *store.FileStore {
	t.Helper()
	st, err := store.NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// oneRecord is a FileStore on a new directory that holds Record "r" in one
// Entry, and the directory of that Record's epoch.
func oneRecord(t *testing.T) (st *store.FileStore, dir, epoch string) {
	t.Helper()
	dir = t.TempDir()
	st = openDir(t, dir)
	if err := st.Create(context.Background(), "r", []record.Entry{fileEntry(1, core.EventKindSessionCreated)}, fileSummary(1)); err != nil {
		t.Fatal(err)
	}
	epochs, err := os.ReadDir(filepath.Join(dir, "r"))
	if err != nil || len(epochs) != 1 {
		t.Fatalf("epoch directories = %v, %v", epochs, err)
	}
	return st, dir, filepath.Join(dir, "r", epochs[0].Name())
}
