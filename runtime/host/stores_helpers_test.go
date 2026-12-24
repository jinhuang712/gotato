package host_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// This file holds the Stores that fail, block, count or report for a test, and
// the reads of what one stored. They embed testkit.StoreParts.

// claimOf is the Claim that the facts of a stored Session last name. It reads
// the Record through the store: the Runner's Record answers a Document, which
// carries no Claim.
func claimOf(t *testing.T, st store.Store, id string) record.Claim {
	t.Helper()
	rcd, err := store.View(context.Background(), st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	return rcd.Claim()
}

// viewOf reads a stored Session's whole Record, for the methods a Document does
// not have (Segments, SpilledResults, Claim, Len).
func viewOf(t *testing.T, st store.Store, id string) *record.Record {
	t.Helper()
	rcd, err := store.View(context.Background(), st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	return rcd
}

// plant stores a Record as an earlier version, a migration or another process
// would, bypassing the Runner, and returns its ID.
func plant(t *testing.T, st store.Store, options ...record.Option) string {
	t.Helper()
	rcd := record.New(options...)
	if _, err := store.CreateWriter(context.Background(), st.Records, rcd, "planter", store.WithIdle()); err != nil {
		t.Fatal(err)
	}
	return rcd.ID()
}

// errConnReset is the raw error a faulty store returns, as a driver would.
var errConnReset = errors.New("connection reset")

// faultStore fails the store calls a test names with a raw error, and passes
// the others through. A test turns a call on and off while Runs go on.
type faultStore struct {
	testkit.StoreParts

	// err is what a failing call returns, errConnReset when it is nil.
	err error

	mu   sync.Mutex
	down map[string]bool
}

// fail makes the call named op ("Load", "Create", "Append", "Beat", "Delete",
// "Log", "Instance") fail while on is true.
func (s *faultStore) fail(op string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.down == nil {
		s.down = map[string]bool{}
	}
	s.down[op] = on
}

// fault is what the call named op fails with, or nil.
func (s *faultStore) fault(op string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case !s.down[op]:
		return nil
	case s.err != nil:
		return s.err
	}
	return errConnReset
}

func (s *faultStore) Load(ctx context.Context, id string) (record.Loaded, error) {
	if err := s.fault("Load"); err != nil {
		return record.Loaded{}, err
	}
	return s.StoreParts.Load(ctx, id)
}

func (s *faultStore) Create(ctx context.Context, id string, entries []record.Entry, summary record.Header) error {
	if err := s.fault("Create"); err != nil {
		return err
	}
	return s.StoreParts.Create(ctx, id, entries, summary)
}

func (s *faultStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, summary record.Header) error {
	if err := s.fault("Append"); err != nil {
		return err
	}
	return s.StoreParts.Append(ctx, id, after, entries, summary)
}

func (s *faultStore) Beat(ctx context.Context, row store.InstanceRow, ttl time.Duration) error {
	if err := s.fault("Beat"); err != nil {
		return err
	}
	return s.StoreParts.Beat(ctx, row, ttl)
}

func (s *faultStore) Delete(ctx context.Context, id string) error {
	if err := s.fault("Delete"); err != nil {
		return err
	}
	return s.StoreParts.Delete(ctx, id)
}

func (s *faultStore) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	if err := s.fault("Log"); err != nil {
		return nil, err
	}
	return s.StoreParts.Log(ctx, id, after, limit)
}

func (s *faultStore) Instance(ctx context.Context, id string) (store.InstanceState, error) {
	if err := s.fault("Instance"); err != nil {
		return store.InstanceState{}, err
	}
	return s.StoreParts.Instance(ctx, id)
}

// watchedStore tells a test what a stream's catch-up has read, so the test
// goes on when the catch-up has, not after a delay. A stream reads its Record
// on a goroutine of its own: a Log read that returns Events (a batch), the
// read of the first Entry alone that checks the Record's epoch, then a Log
// read that returns nothing, after which the stream is live.
type watchedStore struct {
	testkit.StoreParts

	batches    atomic.Int64 // Log reads that returned Entries
	emptyReads atomic.Int64 // Log reads that returned none
	verifies   atomic.Int64 // reads of the first Entry since the last batch
}

func (w *watchedStore) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	entries, err := w.StoreParts.Log(ctx, id, after, limit)
	switch {
	case after == 0 && limit == 1:
		w.verifies.Add(1)
	case err != nil:
	case len(entries) == 0:
		w.emptyReads.Add(1)
	default:
		w.verifies.Store(0)
		w.batches.Add(1)
	}
	return entries, err
}

// waitLive waits until a catch-up that began after emptyReads was read as base
// has read its last, empty page.
func (w *watchedStore) waitLive(t *testing.T, base int64) {
	t.Helper()
	testkit.Eventually(t, "the stream's catch-up to read its last, empty page", func() bool { return w.emptyReads.Load() > base })
}

// liveStream is a stream that caughtUp, and whose catch-up has read its last,
// empty page, so it follows the Record live.
func (w *watchedStore) liveStream(t *testing.T, runner *host.Runner, id string) *host.SessionStream {
	t.Helper()
	emptyBefore := w.emptyReads.Load()
	stream := caughtUp(t, runner, id)
	w.waitLive(t, emptyBefore)
	return stream
}

// waitBatchRead waits until a catch-up that began after batches was read as
// base has read a batch and checked the Record's epoch, which leaves it
// holding the Events for the client.
func (w *watchedStore) waitBatchRead(t *testing.T, base int64) {
	t.Helper()
	testkit.Eventually(t, "the stream's catch-up to read a batch and check the epoch", func() bool {
		return w.batches.Load() > base && w.verifies.Load() >= 1
	})
}

// kindGate blocks, once per kind, the first Append that carries an Entry of
// that kind, until the test lets it go.
type kindGate struct {
	testkit.StoreParts

	mu    sync.Mutex
	holds map[core.EventKind]*hold
}

type hold struct{ entered, proceed chan struct{} }

func newKindGate(st store.Store, kinds ...core.EventKind) *kindGate {
	g := &kindGate{StoreParts: testkit.PartsOf(st), holds: map[core.EventKind]*hold{}}
	for _, k := range kinds {
		g.holds[k] = &hold{entered: make(chan struct{}), proceed: make(chan struct{})}
	}
	return g
}

func (s *kindGate) Append(ctx context.Context, id string, after uint64, entries []record.Entry, info record.Header) error {
	var hit *hold
	s.mu.Lock()
	for _, e := range entries {
		if h := s.holds[e.Kind]; h != nil {
			hit = h
			delete(s.holds, e.Kind)
			break
		}
	}
	s.mu.Unlock()
	if hit != nil {
		close(hit.entered)
		<-hit.proceed
	}
	return s.StoreParts.Append(ctx, id, after, entries, info)
}

// tallyStore counts the reads and writes of a Store.
type tallyStore struct {
	testkit.StoreParts

	mu      sync.Mutex
	loads   int
	appends int
	// failCheckpoint makes the next Append of a Checkpoint fail once.
	failCheckpoint bool
	// conflicts counts the Appends the store refused as a conflict.
	conflicts int
}

func (s *tallyStore) Load(ctx context.Context, id string) (record.Loaded, error) {
	s.mu.Lock()
	s.loads++
	s.mu.Unlock()
	return s.StoreParts.Load(ctx, id)
}

func (s *tallyStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, summary record.Header) error {
	s.mu.Lock()
	s.appends++
	fail := false
	if s.failCheckpoint {
		for _, entry := range entries {
			fail = fail || entry.IsCheckpoint()
		}
		if fail {
			s.failCheckpoint = false
		}
	}
	s.mu.Unlock()
	if fail {
		return errors.New("the store could not write the checkpoint")
	}
	err := s.StoreParts.Append(ctx, id, after, entries, summary)
	if errors.Is(err, store.ErrConflict) {
		s.mu.Lock()
		s.conflicts++
		s.mu.Unlock()
	}
	return err
}

func (s *tallyStore) Conflicts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conflicts
}

func (s *tallyStore) Loads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loads
}

func (s *tallyStore) Appends() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.appends
}

// sharedStores returns a function that opens handles on one new store of the
// given kind, as several instances share one database.
func sharedStores(t *testing.T, kind string) func() store.Store {
	t.Helper()
	if kind == "memory" {
		backing := testkit.MemStore()
		return func() store.Store { return backing }
	}
	dir := t.TempDir()
	return func() store.Store {
		st, err := store.NewFileStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		return testkit.AsStore(st)
	}
}

// checkReleased fails unless instance released the Session after its last
// Run ended, and the store no longer marks it busy.
func checkReleased(t *testing.T, st store.Store, id, instance string) {
	t.Helper()
	ctx := context.Background()
	entries, err := st.Records.Log(ctx, id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var runEnd, release record.Entry
	for _, entry := range entries {
		switch entry.Kind {
		case core.EventKindRunEnded:
			runEnd = entry
		case core.EventKindSessionReleased:
			release = entry
		}
	}
	if runEnd.Seq == 0 || release.Seq < runEnd.Seq || !isInstance(release.Instance, instance) {
		t.Fatalf("Session %s: run_ended at %d, release at %d by %q; want a release by %s after the Run", id, runEnd.Seq, release.Seq, release.Instance, instance)
	}
	if loaded, err := st.Records.Load(ctx, id); err != nil || testkit.Held(loaded) {
		t.Fatalf("Session %s summary = %+v, %v; want idle", id, loaded.Header.Info, err)
	}
}

// killableStore stops every write and renewal once its instance is killed.
type killableStore struct {
	testkit.StoreParts

	dead atomic.Bool
}

func (s *killableStore) Create(ctx context.Context, id string, entries []record.Entry, summary record.Header) error {
	if s.dead.Load() {
		return errKilled
	}
	return s.StoreParts.Create(ctx, id, entries, summary)
}

func (s *killableStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, summary record.Header) error {
	if s.dead.Load() {
		return errKilled
	}
	return s.StoreParts.Append(ctx, id, after, entries, summary)
}

func (s *killableStore) Beat(ctx context.Context, row store.InstanceRow, ttl time.Duration) error {
	if s.dead.Load() {
		return errKilled
	}
	return s.StoreParts.Beat(ctx, row, ttl)
}

// listAll returns every Record of a Store's listing, paging through it.
func listAll(ctx context.Context, st store.Store) ([]record.Info, error) {
	lister, ok := st.Records.(store.Lister)
	if !ok {
		return nil, errors.New("the Records do not list")
	}
	var all []record.Info
	var q store.ListQuery
	for {
		page, err := lister.List(ctx, q)
		if err != nil {
			return nil, err
		}
		all = append(all, page.Infos...)
		if page.Next == "" {
			return all, nil
		}
		q.Cursor = page.Next
	}
}

// errDiskFull is what a testkit.FailingStore of these tests fails with.
var errDiskFull = errors.New("store: disk full")
