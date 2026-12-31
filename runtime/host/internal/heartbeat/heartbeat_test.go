package heartbeat

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/runtime/host/internal/clock"
	"github.com/jinhuang712/gotato/runtime/host/internal/clock/clocktest"
	"github.com/jinhuang712/gotato/runtime/store"
)

// flaky is a Liveness store a test can make refuse a renewal, and which counts
// those it took.
type flaky struct {
	store.Liveness

	beats atomic.Int32
	down  atomic.Bool
	// expire makes a renewal of the named row answer store.ErrExpired.
	expire atomic.Value
	// removing is told of a row before it is removed.
	removing func(name string)
}

func (f *flaky) Beat(ctx context.Context, row store.InstanceRow, ttl time.Duration) error {
	if f.down.Load() {
		return errors.New("store is down")
	}
	if name, _ := f.expire.Load().(string); name != "" && name == row.ID && ttl > 0 {
		return store.ErrExpired
	}
	if ttl > 0 {
		f.beats.Add(1)
	} else if f.removing != nil {
		f.removing(row.ID)
	}
	return f.Liveness.Beat(ctx, row, ttl)
}

type recorder struct {
	mu      sync.Mutex
	lapsed  []string
	renamed int
}

func (r *recorder) config(st store.Liveness, c clock.Clock) Config {
	return Config{
		Store: st, Clock: c, Label: "pod", Address: "http://pod:8080", TTL: 9 * time.Second,
		OnLapse:  func(name string) { r.mu.Lock(); r.lapsed = append(r.lapsed, name); r.mu.Unlock() },
		OnRename: func() { r.mu.Lock(); r.renamed++; r.mu.Unlock() },
	}
}

func TestLiveWritesTheRowOnceAndRenewsItEveryThirdOfTheTTL(t *testing.T) {
	ctx := context.Background()
	c := clocktest.New(time.Unix(1000, 0))
	st := &flaky{Liveness: store.NewMemoryStore()}
	rec := &recorder{}
	row := New(rec.config(st, c))
	t.Cleanup(func() { _ = row.Close(ctx) })

	if state, _ := st.Instance(ctx, row.Name()); state.Alive {
		t.Fatal("a Row wrote its row before Live")
	}
	if row.Lapsed() {
		t.Fatal("a Row that has not written reports lapsed")
	}
	if err := row.Live(ctx); err != nil {
		t.Fatal(err)
	}
	state, _ := st.Instance(ctx, row.Name())
	if !state.Alive || state.Address != "http://pod:8080" {
		t.Fatalf("row = %+v, want alive with the address", state)
	}
	first := st.beats.Load()
	c.Advance(10 * time.Second)
	if got := st.beats.Load() - first; got != 3 {
		t.Fatalf("%d renewals in 10s at a TTL of 9s, want 3", got)
	}
	if err := row.Guard(row.Name()); err != nil {
		t.Fatalf("Guard of a renewed row = %v", err)
	}
}

func TestGuardRefusesOnceRenewalsFailAndTellsOnce(t *testing.T) {
	ctx := context.Background()
	c := clocktest.New(time.Unix(1000, 0))
	st := &flaky{Liveness: store.NewMemoryStore()}
	rec := &recorder{}
	row := New(rec.config(st, c))
	t.Cleanup(func() { _ = row.Close(ctx) })
	if err := row.Live(ctx); err != nil {
		t.Fatal(err)
	}

	st.down.Store(true)
	c.Advance(9 * time.Second)
	for range 3 {
		if err := row.Guard(row.Name()); err != ErrLapsed {
			t.Fatalf("Guard = %v, want ErrLapsed", err)
		}
	}
	if !row.Lapsed() {
		t.Fatal("Lapsed = false with the renewals failing for a whole TTL")
	}
	if len(rec.lapsed) != 1 || rec.lapsed[0] != row.Name() {
		t.Fatalf("OnLapse calls = %v, want one for %s", rec.lapsed, row.Name())
	}

	st.down.Store(false)
	c.Advance(3 * time.Second)
	if err := row.Guard(row.Name()); err != nil {
		t.Fatalf("Guard after the store answered again = %v", err)
	}
}

func TestExpiredRowTakesANewNameAndRefusesTheOldOne(t *testing.T) {
	ctx := context.Background()
	c := clocktest.New(time.Unix(1000, 0))
	st := &flaky{Liveness: store.NewMemoryStore()}
	rec := &recorder{}
	row := New(rec.config(st, c))
	t.Cleanup(func() { _ = row.Close(ctx) })
	if err := row.Live(ctx); err != nil {
		t.Fatal(err)
	}
	old := row.Name()

	st.expire.Store(old)
	c.Advance(3 * time.Second)
	if row.Name() == old {
		t.Fatal("the Row kept its name after its row expired")
	}
	if rec.renamed != 1 {
		t.Fatalf("OnRename calls = %d, want 1", rec.renamed)
	}
	if err := row.Guard(old); err != ErrLapsed {
		t.Fatalf("Guard of the old name = %v, want ErrLapsed for good", err)
	}
	if err := row.Guard(row.Name()); err != nil {
		t.Fatalf("Guard of the new name = %v", err)
	}
	if state, _ := st.Instance(ctx, row.Name()); !state.Alive {
		t.Fatal("the new name has no live row")
	}
}

// The copies of the old name are of no use from the moment the new name is in
// force, so they go before the Row asks the store for anything more.
func TestTheRenameIsToldBeforeTheOldRowIsRemoved(t *testing.T) {
	ctx := context.Background()
	c := clocktest.New(time.Unix(1000, 0))
	st := &flaky{Liveness: store.NewMemoryStore()}
	rec := &recorder{}
	row := New(rec.config(st, c))
	t.Cleanup(func() { _ = row.Close(ctx) })
	if err := row.Live(ctx); err != nil {
		t.Fatal(err)
	}
	told := -1
	st.removing = func(string) { told = rec.renamed }
	st.expire.Store(row.Name())
	c.Advance(3 * time.Second)
	if told != 1 {
		t.Fatalf("%d renames were told when the old row was removed, want 1", told)
	}
}

// A machine that slept wakes with its row expired and its next renewal as far off
// as it was. A write does not wait for that: Live takes the new name at once.
func TestLiveRenewsARowThatLapsedInASleep(t *testing.T) {
	ctx := context.Background()
	c := clocktest.New(time.Unix(1000, 0))
	st := &flaky{Liveness: store.NewMemoryStore()}
	rec := &recorder{}
	row := New(rec.config(st, c))
	t.Cleanup(func() { _ = row.Close(ctx) })
	if err := row.Live(ctx); err != nil {
		t.Fatal(err)
	}
	old := row.Name()
	st.expire.Store(old)
	c.SetBack(-time.Hour)
	if err := row.Guard(old); err != ErrLapsed {
		t.Fatalf("Guard after an hour of sleep = %v, want ErrLapsed", err)
	}
	if err := row.Live(ctx); err != nil {
		t.Fatal(err)
	}
	if err := row.Guard(row.Name()); err != nil || row.Name() == old || rec.renamed != 1 {
		t.Fatalf("Guard after Live = %v, with the name %s (was %s) and %d renames", err, row.Name(), old, rec.renamed)
	}
}

// A clock that is set back makes every renewal look new, so the guard takes a
// renewal in the future as no proof, and the next one repairs it.
func TestAClockSetBackDoesNotKeepADeadRowAlive(t *testing.T) {
	ctx := context.Background()
	c := clocktest.New(time.Unix(100_000, 0))
	st := &flaky{Liveness: store.NewMemoryStore()}
	row := New((&recorder{}).config(st, c))
	t.Cleanup(func() { _ = row.Close(ctx) })
	if err := row.Live(ctx); err != nil {
		t.Fatal(err)
	}
	c.SetBack(time.Hour)
	if err := row.Guard(row.Name()); err != ErrLapsed || !row.Lapsed() {
		t.Fatalf("Guard after the clock was set back = %v, Lapsed = %v, want ErrLapsed", err, row.Lapsed())
	}
	c.Advance(3 * time.Second)
	if err := row.Guard(row.Name()); err != nil {
		t.Fatalf("Guard after the next renewal = %v", err)
	}
}

func TestMarkDrainingIsCarriedByTheRow(t *testing.T) {
	ctx := context.Background()
	c := clocktest.New(time.Unix(1000, 0))
	st := &flaky{Liveness: store.NewMemoryStore()}
	row := New((&recorder{}).config(st, c))
	t.Cleanup(func() { _ = row.Close(ctx) })

	// Before the first write there is no row to mark: the mark rides on the first renewal.
	if err := row.MarkDraining(ctx); err != nil {
		t.Fatal(err)
	}
	if err := row.Live(ctx); err != nil {
		t.Fatal(err)
	}
	if state, _ := st.Instance(ctx, row.Name()); !state.Draining {
		t.Fatal("the row does not say draining")
	}
}

func TestCloseRemovesTheRowAndRefusesLaterWrites(t *testing.T) {
	ctx := context.Background()
	c := clocktest.New(time.Unix(1000, 0))
	st := &flaky{Liveness: store.NewMemoryStore()}
	rec := &recorder{}
	row := New(rec.config(st, c))
	if err := row.Live(ctx); err != nil {
		t.Fatal(err)
	}
	name := row.Name()
	if err := row.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := row.Close(ctx); err != nil {
		t.Fatalf("closing twice = %v", err)
	}
	if state, _ := st.Instance(ctx, name); state.Alive {
		t.Fatal("the row is alive after Close")
	}
	if err := row.Live(ctx); err != ErrClosed {
		t.Fatalf("Live after Close = %v, want ErrClosed", err)
	}
	before := st.beats.Load()
	c.Advance(time.Minute)
	if st.beats.Load() != before {
		t.Fatal("the renewals went on after Close")
	}
}

func TestLapsedTellsTheGuardFromOtherConflicts(t *testing.T) {
	if !Lapsed(ErrLapsed) {
		t.Fatal("Lapsed missed the guard's own refusal")
	}
	if Lapsed(ErrClosed) || Lapsed(store.ErrConflict) || Lapsed(nil) {
		t.Fatal("Lapsed matched a refusal that is not the guard's")
	}
	if !errors.Is(ErrLapsed, store.ErrConflict) {
		t.Fatal("ErrLapsed does not match store.ErrConflict, so a lost-race check would miss it")
	}
}
