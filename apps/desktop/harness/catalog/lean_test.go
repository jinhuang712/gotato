package catalog

import (
	"reflect"
	"runtime"
	"slices"
	"testing"
)

// leanAllocLimit is the most a Store may allocate to give the catalog with
// the models of one provider: far less than the whole catalog decoded.
const leanAllocLimit = 1 << 20

// keepOnly keeps the models of the providers of ids.
func keepOnly(ids ...string) func(string, Provider) bool {
	return func(id string, _ Provider) bool { return slices.Contains(ids, id) }
}

// A Store gives every provider, and the models of only the providers it is
// asked for, as the embedded catalog states them.
func TestAStoreHoldsOnlyTheModelsAskedFor(t *testing.T) {
	whole := Embedded()
	c, err := NewStore(StoreConfig{Dir: t.TempDir()}).Lean(keepOnly("anthropic"))
	if err != nil || len(c.Providers) != len(whole.Providers) {
		t.Fatalf("lean = %d providers (%v), want %d", len(c.Providers), err, len(whole.Providers))
	}
	for id, p := range c.Providers {
		want := whole.Providers[id]
		if id != "anthropic" {
			want.Models = nil
		}
		if !reflect.DeepEqual(p, want) {
			t.Errorf("provider %s = %+v, want %+v", id, p, want)
		}
	}
}

// Asked for every provider, a Store gives the whole embedded catalog.
func TestAStoreAskedForAllIsTheWholeCatalog(t *testing.T) {
	all := func(string, Provider) bool { return true }
	c, err := NewStore(StoreConfig{}).Lean(all)
	if err != nil || !reflect.DeepEqual(c, Embedded()) {
		t.Errorf("lean of all differs from the embedded catalog (%v)", err)
	}
}

// A Store reads the catalog through without holding all of it.
func TestAStoreReadsTheCatalogLightly(t *testing.T) {
	s := NewStore(StoreConfig{Dir: t.TempDir()})
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := s.Lean(keepOnly("anthropic")); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if got := after.TotalAlloc - before.TotalAlloc; got >= leanAllocLimit {
		t.Errorf("Lean allocated %d bytes, want less than %d", got, leanAllocLimit)
	}
}
