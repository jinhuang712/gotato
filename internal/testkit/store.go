package testkit

import (
	"context"
	"errors"

	"github.com/jinhuang712/gotato/internal/recordlink"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// StoreParts is a Store as one value with every method, for a test double that
// embeds it and overrides some. Its List passes through when the Records it
// holds list.
type StoreParts struct {
	store.Records
	store.Liveness
}

// PartsOf makes the parts of a Store.
func PartsOf(s store.Store) StoreParts {
	return StoreParts{Records: s.Records, Liveness: s.Liveness}
}

// List implements store.Lister through the Records.
func (p StoreParts) List(ctx context.Context, q store.ListQuery) (store.ListPage, error) {
	lister, ok := p.Records.(store.Lister)
	if !ok {
		return store.ListPage{}, errors.New("the Records do not list")
	}
	return lister.List(ctx, q)
}

// AsStore makes a Store of one value that is both of its Extensions.
func AsStore(s interface {
	store.Records
	store.Liveness
}) store.Store {
	return store.Store{Records: s, Liveness: s}
}

// MemStore is a Store of one new MemoryStore.
func MemStore() store.Store { return AsStore(store.NewMemoryStore()) }

// fromLoaded rebuilds a Record from one load of it, as a store's Writer does.
var fromLoaded = recordlink.FromLoaded.(func(record.Loaded) (*record.Record, error))

// Held rebuilds a loaded Record from its facts and reports whether its writer
// holds it: busy, or with a Run in flight. It panics when the facts do not
// make a Record.
func Held(loaded record.Loaded) bool {
	rec, err := fromLoaded(loaded)
	if err != nil {
		panic(err)
	}
	_, held := rec.Holder()
	return held
}

// StoreParts implements this Extension, which the compiler checks here.
var _ store.Lister = StoreParts{}
