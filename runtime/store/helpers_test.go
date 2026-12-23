package store_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/recordlink"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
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

// fromLoaded rebuilds a Record from one load of it, as a store's Writer does.
var fromLoaded = recordlink.FromLoaded.(func(record.Loaded) (*record.Record, error))

// heldOf rebuilds a Loaded Record from its facts and reports whether its
// writer holds it: busy, or with a Run in flight.
func heldOf(t *testing.T, loaded record.Loaded) bool {
	t.Helper()
	rec, err := fromLoaded(loaded)
	if err != nil {
		t.Fatal(err)
	}
	_, held := rec.Holder()
	return held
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
