package store_test

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// loadsSame fails the test unless kept, which loaded the Record before, loads
// what a store that sees the directory for the first time does.
func loadsSame(t *testing.T, step string, dir string, kept *store.FileStore) {
	t.Helper()
	got, gotErr := kept.Load(t.Context(), "r")
	want, wantErr := openDir(t, dir).Load(t.Context(), "r")
	if !errors.Is(gotErr, wantErr) || !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: Load = %+v, %v\nwant %+v, %v", step, got, gotErr, want, wantErr)
	}
}

// Whatever two processes write, a store that goes on from its last Load reads
// what one that reads every file does: Messages, log Entries, Segments and
// Checkpoints, several writes at a time, and a Record deleted and made again.
func TestFileStoreLoadsOnFromItsLastLoad(t *testing.T) {
	t.Parallel()
	ctx, dir := t.Context(), t.TempDir()
	ours, other := openDir(t, dir), openDir(t, dir)
	random := rand.New(rand.NewPCG(1, 2))
	kinds := []core.EventKind{
		core.EventKindMessageCommitted, core.EventKindMessageCommitted, core.EventKindMessageCommitted,
		core.EventKindSegmentClosed, core.EventKindCompactionEnded, core.EventKindContextBuilt,
	}
	epoch, last := 0, uint64(0)
	create := func() {
		epoch, last = epoch+1, 1
		if err := other.Create(ctx, "r", []record.Entry{fileEntry(1, core.EventKindSessionCreated)}, epochSummary(fmt.Sprint("e", epoch), 1)); err != nil {
			t.Fatal(err)
		}
	}
	create()
	for step := range 150 {
		for range random.IntN(4) {
			var entries []record.Entry
			for range 1 + random.IntN(3) {
				kind := kinds[random.IntN(len(kinds))]
				entry := record.Entry{Seq: last + uint64(len(entries)) + 1, Kind: kind, Layer: record.LayerFact, Data: fmt.Appendf(nil, `{"n":%d}`, random.IntN(100))}
				if kind == core.EventKindContextBuilt {
					entry.Layer = record.LayerLog
				}
				entries = append(entries, entry)
			}
			writer := []*store.FileStore{ours, other}[random.IntN(2)]
			if err := writer.Append(ctx, "r", last, entries, epochSummary(fmt.Sprint("e", epoch), last+uint64(len(entries)))); err != nil {
				t.Fatal(err)
			}
			last += uint64(len(entries))
		}
		if random.IntN(25) == 0 {
			if err := other.Delete(ctx, "r"); err != nil {
				t.Fatal(err)
			}
			if random.IntN(2) == 0 {
				loadsSame(t, fmt.Sprint("step ", step, ", deleted"), dir, ours)
			}
			create()
		}
		loadsSame(t, fmt.Sprint("step ", step), dir, ours)
	}
}

// A prompt loads its Session several times, and a long one has thousands of
// files: only those written since the last Load are opened.
func TestFileStoreOpensAWriteOnce(t *testing.T) {
	t.Parallel()
	st, dir, epoch := oneRecord(t)
	ctx := t.Context()
	if _, err := st.Load(ctx, "r"); err != nil {
		t.Fatal(err)
	}
	if err := openDir(t, dir).Append(ctx, "r", 1, []record.Entry{fileEntry(2, core.EventKindMessageCommitted)}, fileSummary(2)); err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(epoch, "00000000000000000001.json")
	if err := os.WriteFile(first, []byte("read again"), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := st.Load(ctx, "r")
	if err != nil || loaded.Seq != 2 || len(loaded.Entries) != 2 || loaded.Header.Info.Messages != 2 {
		t.Fatalf("Load after another write = %+v, %v; want both Entries and the last Header, with the first file not read again", loaded, err)
	}
}

// What a caller does to a Loaded is not seen by the next one.
func TestFileStoreLoadsShareNothing(t *testing.T) {
	t.Parallel()
	_, _, st := lookStores(t)
	load := func() record.Loaded {
		loaded, err := st.Load(t.Context(), "r")
		if err != nil {
			t.Fatal(err)
		}
		return loaded
	}
	first := load()
	first.Entries[0].Data[0], first.Entries[1].Seq = 'x', 99
	first.Header.Info.Metadata["title"] = "changed"
	second := load()
	if !bytes.Equal(second.Entries[0].Data, []byte(`{}`)) || second.Entries[1].Seq != 2 || second.Header.Info.Metadata["title"] != "r" {
		t.Fatalf("a later Load = %+v, want it as stored", second)
	}
}

// The Records a store keeps have a bound together, the last one is kept however
// large it is, and a deleted one is not kept.
func TestFileStoreKeepsFewLoads(t *testing.T) {
	t.Parallel()
	ctx, st := t.Context(), openDir(t, t.TempDir())
	add := func(id string, size int) {
		t.Helper()
		data := []byte(`"` + string(bytes.Repeat([]byte("a"), size)) + `"`)
		header := fileSummary(1)
		header.Info.ID = id
		if err := st.Create(ctx, id, []record.Entry{{Seq: 1, Kind: core.EventKindSessionCreated, Layer: record.LayerFact, Data: data}}, header); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Load(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	const half = store.LoadsRoom / 2
	add("a", half)
	add("b", half)
	add("c", half)
	if got := store.KeptLoads(st); !reflect.DeepEqual(got, []string{"b", "c"}) {
		t.Fatalf("kept %v, want the last one and the one that has room beside it", got)
	}
	if _, err := st.Load(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	add("large", 3*half)
	if got := store.KeptLoads(st); !reflect.DeepEqual(got, []string{"b", "large"}) {
		t.Fatalf("kept %v, want the large one beside the one used last", got)
	}
	if err := st.Delete(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if got := store.KeptLoads(st); !reflect.DeepEqual(got, []string{"large"}) {
		t.Fatalf("kept %v after a Delete, want the deleted one gone", got)
	}
}
