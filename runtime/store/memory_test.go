package store

import (
	"context"
	"testing"

	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
)

// A caller that changes the Metadata of a Load or List result, or of the
// Header it passed in, must not change what the store holds.
func TestMemoryStoreKeepsItsHeaderApart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := NewMemoryStore()
	h := record.Header{Epoch: "e", Info: record.Info{ID: "n", Metadata: map[string]string{"k": "first"}}}
	entries := []record.Entry{{Seq: 1, Layer: record.LayerFact, Kind: core.EventKindSessionCreated, Data: []byte(`{}`)}}
	if err := store.Create(ctx, "n", entries, h); err != nil {
		t.Fatal(err)
	}
	h.Info.Metadata["k"] = "changed by the caller"
	loaded, err := store.Load(ctx, "n")
	if err != nil {
		t.Fatal(err)
	}
	loaded.Header.Info.Metadata["k"] = "changed by Load's caller"
	page, err := store.List(ctx, ListQuery{})
	if err != nil {
		t.Fatal(err)
	}
	page.Infos[0].Metadata["k"] = "changed by List's caller"
	again, err := store.Load(ctx, "n")
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Header.Info.Metadata["k"]; got != "first" {
		t.Fatalf("the store's Metadata = %q, want %q", got, "first")
	}
}
