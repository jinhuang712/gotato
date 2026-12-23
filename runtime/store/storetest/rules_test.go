package storetest_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
	"github.com/jinhuang712/gotato/runtime/store/storetest"
)

// mem is a MemoryStore with one rule of the store contract broken. Each mutant
// below breaks exactly one rule written in the doc of store.Records,
// store.Liveness or store.Lister; the matching suite must fail every one
// of them.
type mem struct {
	*store.MemoryStore

	// hooks; nil means the real behavior
	append   func(m *mem, ctx context.Context, id string, after uint64, e []record.Entry, h record.Header) error
	create   func(m *mem, ctx context.Context, id string, e []record.Entry, h record.Header) error
	load     func(m *mem, ctx context.Context, id string) (record.Loaded, error)
	log      func(m *mem, ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error)
	del      func(m *mem, ctx context.Context, id string) error
	beat     func(m *mem, ctx context.Context, row store.InstanceRow, ttl time.Duration) error
	instance func(m *mem, ctx context.Context, id string) (store.InstanceState, error)
}

func (m *mem) Append(ctx context.Context, id string, after uint64, e []record.Entry, h record.Header) error {
	if m.append != nil {
		return m.append(m, ctx, id, after, e, h)
	}
	return m.MemoryStore.Append(ctx, id, after, e, h)
}

func (m *mem) Create(ctx context.Context, id string, e []record.Entry, h record.Header) error {
	if m.create != nil {
		return m.create(m, ctx, id, e, h)
	}
	return m.MemoryStore.Create(ctx, id, e, h)
}

func (m *mem) Load(ctx context.Context, id string) (record.Loaded, error) {
	if m.load != nil {
		return m.load(m, ctx, id)
	}
	return m.MemoryStore.Load(ctx, id)
}

func (m *mem) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	if m.log != nil {
		return m.log(m, ctx, id, after, limit)
	}
	return m.MemoryStore.Log(ctx, id, after, limit)
}

func (m *mem) Delete(ctx context.Context, id string) error {
	if m.del != nil {
		return m.del(m, ctx, id)
	}
	return m.MemoryStore.Delete(ctx, id)
}

func (m *mem) Beat(ctx context.Context, row store.InstanceRow, ttl time.Duration) error {
	if m.beat != nil {
		return m.beat(m, ctx, row, ttl)
	}
	return m.MemoryStore.Beat(ctx, row, ttl)
}

func (m *mem) Instance(ctx context.Context, id string) (store.InstanceState, error) {
	if m.instance != nil {
		return m.instance(m, ctx, id)
	}
	return m.MemoryStore.Instance(ctx, id)
}

// survives reports whether the suite passes on a store with the mutation.
func survives(suite func(t *testing.T, shared *store.MemoryStore, mutate func(m *mem)), mutate func(m *mem)) bool {
	tests := []testing.InternalTest{{Name: "suite", F: func(t *testing.T) {
		t.Helper()
		suite(t, store.NewMemoryStore(), mutate)
	}}}
	return testing.RunTests(func(string, string) (bool, error) { return true, nil }, tests)
}

func records(t *testing.T, _ *store.MemoryStore, mutate func(m *mem)) {
	t.Helper()
	storetest.RunRecords(t, func() (storetest.Open, func(), error) {
		shared := store.NewMemoryStore()
		return func() store.Records {
			m := &mem{MemoryStore: shared}
			mutate(m)
			return m
		}, nil, nil
	})
}

func liveness(t *testing.T, _ *store.MemoryStore, mutate func(m *mem)) {
	t.Helper()
	storetest.RunLiveness(t, func() (storetest.OpenLiveness, func(), error) {
		shared := store.NewMemoryStore()
		return func() store.Liveness {
			m := &mem{MemoryStore: shared}
			mutate(m)
			return m
		}, nil, nil
	})
}

func TestTheSuiteCatchesEachBrokenStoreRule(t *testing.T) {
	type mutant struct {
		suite  func(t *testing.T, shared *store.MemoryStore, mutate func(m *mem))
		mutate func(m *mem)
	}
	mutants := map[string]mutant{
		// Rule 3: an epoch that is not the stored Record's is ErrNotFound, "checked before the position".
		"position-checked-before-epoch": {records, func(m *mem) {
			m.append = func(m *mem, ctx context.Context, id string, after uint64, e []record.Entry, h record.Header) error {
				if loaded, err := m.MemoryStore.Load(ctx, id); err == nil && loaded.Seq != after {
					return store.ErrConflict
				}
				return m.MemoryStore.Append(ctx, id, after, e, h)
			}
		}},
		// Liveness rule: Beat renews the row, and replaces its Draining flag and Address.
		"beat-keeps-first-row": {liveness, func(m *mem) {
			m.beat = func(m *mem, ctx context.Context, row store.InstanceRow, ttl time.Duration) error {
				if state, err := m.MemoryStore.Instance(ctx, row.ID); err == nil && state.Alive && ttl > 0 {
					row.Draining, row.Address = state.Draining, state.Address
				}
				return m.MemoryStore.Beat(ctx, row, ttl)
			}
		}},
		"beat-does-not-renew": {liveness, func(m *mem) {
			m.beat = func(m *mem, ctx context.Context, row store.InstanceRow, ttl time.Duration) error {
				if state, err := m.MemoryStore.Instance(ctx, row.ID); err == nil && state.Alive && ttl > 0 {
					return nil
				}
				return m.MemoryStore.Beat(ctx, row, ttl)
			}
		}},
		// Liveness rule: a Beat with a ttl of 0 on a missing row is not an error.
		"beat-zero-on-missing-row-fails": {liveness, func(m *mem) {
			m.beat = func(m *mem, ctx context.Context, row store.InstanceRow, ttl time.Duration) error {
				if state, _ := m.MemoryStore.Instance(ctx, row.ID); ttl <= 0 && !state.Alive {
					if err := m.MemoryStore.Beat(ctx, row, 0); err != nil {
						return err
					}
					return errors.New("no such row")
				}
				return m.MemoryStore.Beat(ctx, row, ttl)
			}
		}},
		// Create of one ID by two Instances at once: exactly one wins.
		"create-race-overwrites": {records, func(m *mem) {
			m.create = func(m *mem, ctx context.Context, id string, e []record.Entry, h record.Header) error {
				if _, err := m.MemoryStore.Load(ctx, id); err == nil {
					return store.ErrExists
				}
				time.Sleep(20 * time.Millisecond)
				_ = m.MemoryStore.Delete(ctx, id)
				return m.MemoryStore.Create(ctx, id, e, h)
			}
		}},
		// Log after the head is an empty answer.
		"log-past-head-is-an-error": {records, func(m *mem) {
			m.log = func(m *mem, ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
				if loaded, err := m.MemoryStore.Load(ctx, id); err == nil && after > loaded.Seq {
					return nil, record.ErrNotFound
				}
				return m.MemoryStore.Log(ctx, id, after, limit)
			}
		}},
		// Delete of Record "a" must not touch Record "ab".
		"delete-removes-prefix-siblings": {records, func(m *mem) {
			m.del = func(m *mem, ctx context.Context, id string) error {
				page, _ := m.List(ctx, store.ListQuery{Limit: 1000})
				err := m.MemoryStore.Delete(ctx, id)
				for _, info := range page.Infos {
					if info.ID != id && len(info.ID) > len(id) && info.ID[:len(id)] == id {
						_ = m.MemoryStore.Delete(ctx, info.ID)
					}
				}
				return err
			}
		}},
		// Load must return the Header of the write its Entries are of.
		"load-returns-the-header-of-the-first-write": {records, func(m *mem) {
			m.load = func(m *mem, ctx context.Context, id string) (record.Loaded, error) {
				loaded, err := m.MemoryStore.Load(ctx, id)
				if err == nil && loaded.Seq > 1 {
					loaded.Header.Info.Messages = 1
				}
				return loaded, err
			}
		}},
		// Append replaces the whole Header, also the fields that rarely change.
		"append-keeps-the-first-metadata": {records, func(m *mem) {
			m.append = func(m *mem, ctx context.Context, id string, after uint64, e []record.Entry, h record.Header) error {
				if loaded, err := m.MemoryStore.Load(ctx, id); err == nil {
					h.Info.Metadata = loaded.Header.Info.Metadata
				}
				return m.MemoryStore.Append(ctx, id, after, e, h)
			}
		}},
		// Rule 1: a load starts at the last Checkpoint, whichever kind it is of.
		"load-does-not-know-session-rewound": {records, func(m *mem) {
			m.load = func(m *mem, ctx context.Context, id string) (record.Loaded, error) {
				loaded, err := m.MemoryStore.Load(ctx, id)
				if err != nil || loaded.Entries[0].Kind != core.EventKindSessionRewound {
					return loaded, err
				}
				all, err := m.MemoryStore.Log(ctx, id, 0, 0)
				loaded.Entries = slices.DeleteFunc(all, func(e record.Entry) bool { return e.Layer != record.LayerFact })
				return loaded, err
			}
		}},
		// Rule 2: a wrong position is ErrConflict, and a batch that does not follow it invalid_argument.
		"append-refuses-with-an-error-of-its-own": {records, func(m *mem) {
			m.append = func(m *mem, ctx context.Context, id string, after uint64, e []record.Entry, h record.Header) error {
				err := m.MemoryStore.Append(ctx, id, after, e, h)
				if models.IsCode(err, models.CodeInvalidArgument) && h.Epoch != "" && !errors.Is(err, store.ErrInvalidID) {
					return errors.New("constraint violated")
				}
				return err
			}
		}},
		// Every store refuses the IDs that CheckID does, in every call.
		"beat-takes-an-id-with-a-new-line": {liveness, func(m *mem) {
			m.beat = func(m *mem, ctx context.Context, row store.InstanceRow, ttl time.Duration) error {
				if strings.Contains(row.ID, "\n") {
					return nil
				}
				return m.MemoryStore.Beat(ctx, row, ttl)
			}
		}},
	}
	for name, m := range mutants {
		if survives(m.suite, m.mutate) {
			t.Errorf("the suite passes a store that breaks: %s", name)
		}
	}
}
