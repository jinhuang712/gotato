package http_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jinhuang712/gotato/internal/recordlink"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/runtime/store"
)

// claimOf is the Claim that the facts of a stored Session last name, read
// through the store: the Runner's Record answers a Document, which has none.
func claimOf(t *testing.T, st store.Store, id string) record.Claim {
	t.Helper()
	rec, err := store.View(context.Background(), st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	return rec.Claim()
}

// storeValue is a value that is both Extensions of a Store.
type storeValue interface {
	store.Records
	store.Liveness
}

// asStore makes a Store of one value that is both Records and Liveness.
func asStore(s storeValue) store.Store { return store.Store{Records: s, Liveness: s} }

// memStore is a Store of one new MemoryStore.
func memStore() store.Store { return asStore(store.NewMemoryStore()) }

// parts is a Store as one value with every method, for a test double that
// wraps a Store and overrides some. Its List passes through when the Records
// it holds list.
type parts struct {
	store.Records
	store.Liveness
}

// partsOf makes the parts of a Store.
func partsOf(s store.Store) parts { return parts{Records: s.Records, Liveness: s.Liveness} }

func (p parts) List(ctx context.Context, q store.ListQuery) (store.ListPage, error) {
	lister, ok := p.Records.(store.Lister)
	if !ok {
		return store.ListPage{}, errors.New("the Records do not list")
	}
	return lister.List(ctx, q)
}

// fromLoaded rebuilds a Record from one load of it, as a store's Writer does.
var fromLoaded = recordlink.FromLoaded.(func(record.Loaded) (*record.Record, error))

// heldOf rebuilds a Loaded Record from its facts and reports whether its
// writer holds it: busy, or with a Run in flight.
func heldOf(loaded record.Loaded) bool {
	rec, err := fromLoaded(loaded)
	if err != nil {
		panic(err)
	}
	_, held := rec.Holder()
	return held
}
