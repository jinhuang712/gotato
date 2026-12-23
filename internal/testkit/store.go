package testkit

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/jinhuang712/gotato/core"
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

// FailingStore is a Store whose writes fail when they hold an Entry of one kind.
type FailingStore struct {
	StoreParts

	err error

	mu   sync.Mutex
	kind core.EventKind
}

// NewFailingStore is a FailingStore over a new MemoryStore whose writes of kind
// fail with err. With an empty kind every write passes until FailOn names one.
func NewFailingStore(kind core.EventKind, err error) *FailingStore {
	return &FailingStore{StoreParts: PartsOf(MemStore()), err: err, kind: kind}
}

// FailOn has the writes from now on fail when they hold an Entry of kind.
func (s *FailingStore) FailOn(kind core.EventKind) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.kind = kind
}

func (s *FailingStore) failure(entries []record.Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.ContainsFunc(entries, func(entry record.Entry) bool { return entry.Kind == s.kind }) {
		return s.err
	}
	return nil
}

// Create implements store.Records.
func (s *FailingStore) Create(ctx context.Context, id string, entries []record.Entry, header record.Header) error {
	if err := s.failure(entries); err != nil {
		return err
	}
	return s.StoreParts.Create(ctx, id, entries, header)
}

// Append implements store.Records.
func (s *FailingStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, header record.Header) error {
	if err := s.failure(entries); err != nil {
		return err
	}
	return s.StoreParts.Append(ctx, id, after, entries, header)
}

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
