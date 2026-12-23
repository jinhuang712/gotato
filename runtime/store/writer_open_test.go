package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// watchedStore calls onWrite with the context of every write before it makes
// it, and fails the write with what onWrite returns.
type watchedStore struct {
	*store.MemoryStore

	onWrite func(ctx context.Context) error
}

func (s watchedStore) Create(ctx context.Context, id string, entries []record.Entry, h record.Header) error {
	if err := s.onWrite(ctx); err != nil {
		return err
	}
	return s.MemoryStore.Create(ctx, id, entries, h)
}

func (s watchedStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, h record.Header) error {
	if err := s.onWrite(ctx); err != nil {
		return err
	}
	return s.MemoryStore.Append(ctx, id, after, entries, h)
}

// The first write of a Record is a write like any other: a stalled store cannot
// hold it for good, and a caller that goes away in the middle of it does not cut
// it.
func TestTheFirstWriteIsBoundedAndLandsWhole(t *testing.T) {
	t.Parallel()
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	var bounded bool
	st := watchedStore{store.NewMemoryStore(), func(write context.Context) error {
		until, ok := write.Deadline()
		bounded = ok && time.Until(until) <= time.Minute
		leave()
		return write.Err()
	}}
	if _, err := store.CreateWriter(ctx, st, record.New(record.WithID("r")), "a"); err != nil {
		t.Fatalf("CreateWriter whose caller left during the write = %v, want the Record", err)
	}
	if !bounded {
		t.Error("the first write has no time limit")
	}
	if _, err := st.Load(t.Context(), "r"); err != nil {
		t.Errorf("the Record after its caller left: %v", err)
	}
	// A caller that is gone before the write starts none.
	if _, err := store.CreateWriter(ctx, st, record.New(record.WithID("late")), "a"); !errors.Is(err, context.Canceled) {
		t.Errorf("CreateWriter on a canceled context = %v, want context.Canceled", err)
	}
}

// An error to which the store gave a code keeps it, on every write, and only one
// without a code is a store that failed.
func TestAWriteKeepsTheCodeOfTheStoresError(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		err  error
		want models.ErrorCode
	}{
		"a coded error":             {models.ErrorOf(models.CodeInvalidArgument, "x"), models.CodeInvalidArgument},
		"another writer":            {store.ErrConflict, models.CodeConflict},
		"the disk":                  {errDisk, models.CodeStoreFailure},
		"a time limit of the store": {context.DeadlineExceeded, models.CodeStoreFailure},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var fail error
			st := watchedStore{store.NewMemoryStore(), func(context.Context) error { return fail }}
			writer, err := store.CreateWriter(t.Context(), st, record.New(record.WithID("r")), "a")
			if err != nil {
				t.Fatal(err)
			}
			fail = tc.err
			_, created := store.CreateWriter(t.Context(), st, record.New(record.WithID("other")), "a")
			for call, err := range map[string]error{"Create": created, "Append": writer.Release(t.Context())} {
				if !models.IsCode(err, tc.want) || !errors.Is(err, tc.err) {
					t.Errorf("%s = %v, want %s that keeps its cause", call, err, tc.want)
				}
			}
		})
	}
}

// An Event that no Record can hold reached no store, so no store failed, and a
// retry cannot help.
func TestAnEventThatCannotBeStoredIsNoStoreFailure(t *testing.T) {
	t.Parallel()
	writer, err := store.CreateWriter(t.Context(), store.NewMemoryStore(), record.New(record.WithID("r")), "a")
	if err != nil {
		t.Fatal(err)
	}
	_, err = writer.Write(t.Context(), []core.Event{core.EventsSkipped{Header: core.NewHeader("r", "", 0), Skipped: 1}})
	if !models.IsCode(err, models.CodeInternalInvariant) || models.Retryable(err) {
		t.Fatalf("a write of an Event that no Record holds = %v, want internal_invariant", err)
	}
}
