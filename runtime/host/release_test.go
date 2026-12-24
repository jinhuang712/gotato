package host_test

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// loadCountStore counts the Loads that reach the Store. A repair pass opens
// each marked Session from the store, so the count says whether a mark stood.
type loadCountStore struct {
	testkit.StoreParts

	loads atomic.Int32
	hook  func()
}

func (s *loadCountStore) Load(ctx context.Context, id string) (record.Loaded, error) {
	s.loads.Add(1)
	if s.hook != nil {
		s.hook()
	}
	return s.StoreParts.Load(ctx, id)
}

// A Run that holds the Session lock may be the one that marked the Session
// (settle runs inside the lock). The repair pass finds the lock busy and must
// keep the mark, not forget the Session: the next pass looks at it again.
func TestRepairKeepsTheMarkOfASessionWhoseRunStillHoldsTheLock(t *testing.T) {
	t.Parallel()
	store := &loadCountStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	held := holdBeforeReleaseOn(t, testkit.AsStore(store))
	held.runner.MarkUnreleased(held.id)
	held.runner.RepairReleases()
	close(held.hold.proceed)
	<-held.done
	// The Run released the Session itself. A kept mark makes this pass open
	// it from the store; a forgotten one leaves it alone.
	before := store.loads.Load()
	held.runner.RepairReleases()
	if store.loads.Load() == before {
		t.Fatal("the mark was forgotten while a Run held the Session")
	}
}

// A mark set while a repair attempt is under way is a new failure, and the
// attempt's success must not erase it.
func TestRepairDoesNotEraseAMarkSetDuringTheAttempt(t *testing.T) {
	t.Parallel()
	store := &loadCountStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	runner := runnerOf(t, host.Config{Store: testkit.AsStore(store), Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}), DefaultAgent: "echo",
		Heartbeat: host.Heartbeat{TTL: time.Minute}})
	rec, err := runner.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID
	runner.MarkUnreleased(id)
	armed := true
	store.hook = func() {
		if armed {
			armed = false
			runner.MarkUnreleased(id)
		}
	}
	runner.RepairReleases()
	before := store.loads.Load()
	runner.RepairReleases()
	if store.loads.Load() == before {
		t.Fatal("a fresh mark was erased by the attempt that finished after it")
	}
}

// A release that finds the Session gone is not ours to repair: nothing is
// marked, so the next repair pass opens nothing from the store.
func TestAReleaseThatLostTheRecordIsNotMarkedForRepair(t *testing.T) {
	t.Parallel()
	store := &loadCountStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	held := holdBeforeReleaseOn(t, testkit.AsStore(store))
	if err := store.Delete(context.Background(), held.id); err != nil {
		t.Fatal(err)
	}
	close(held.hold.proceed)
	<-held.done
	before := store.loads.Load()
	held.runner.RepairReleases()
	if got := store.loads.Load(); got != before {
		t.Fatalf("the repair pass opened %d Sessions, want none", got-before)
	}
}

// lostAckStore applies an Append and then reports it failed, as a store does
// when the write lands and its answer is lost.
type lostAckStore struct {
	testkit.StoreParts

	armed atomic.Bool
}

func (s *lostAckStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, summary record.Header) error {
	err := s.StoreParts.Append(ctx, id, after, entries, summary)
	if err == nil && s.armed.Load() {
		return errConnReset
	}
	return err
}

// A claim write that landed while the open failed is a Claim with no Writer:
// the repair pass must give it back, or the Session stays busy for good.
func TestAClaimThatLandedWithNoWriterIsGivenBackByTheRepair(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := &lostAckStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	a := instanceRunner(t, testkit.AsStore(store), "instance-a", testkit.EchoModel{}, steadyLiveness)
	s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	store.armed.Store(true)
	if _, err := a.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "go"}); err == nil {
		t.Fatal("the Run succeeded although its claim write reported a failure")
	}
	store.armed.Store(false)
	a.RepairReleases()
	loaded, err := store.Load(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if testkit.Held(loaded) {
		t.Fatalf("the Session is still held after the repair: %+v", loaded.Header.Info)
	}
}

// stalledRepair fails the first release that is written, and holds the second,
// which is its repair, until the test lets go of it.
type stalledRepair struct {
	testkit.StoreParts

	releases, beats  atomic.Int32
	stalled, proceed chan struct{}
}

func (s *stalledRepair) Append(ctx context.Context, id string, after uint64, entries []record.Entry, summary record.Header) error {
	if slices.ContainsFunc(entries, func(e record.Entry) bool { return e.Kind == core.EventKindSessionReleased }) {
		switch s.releases.Add(1) {
		case 1:
			return errConnReset
		case 2:
			close(s.stalled)
			<-s.proceed
		}
	}
	return s.StoreParts.Append(ctx, id, after, entries, summary)
}

func (s *stalledRepair) Beat(ctx context.Context, row store.InstanceRow, ttl time.Duration) error {
	s.beats.Add(1)
	return s.StoreParts.Beat(ctx, row, ttl)
}

// A write of a release outlives the time its caller gave it, so a repair that
// hangs must not hold back the renewals: the Liveness row of the Instance would
// expire, and with it every other Session it runs.
func TestARepairThatHangsDoesNotEndTheInstance(t *testing.T) {
	t.Parallel()
	st := &stalledRepair{StoreParts: testkit.PartsOf(testkit.MemStore()), stalled: make(chan struct{}), proceed: make(chan struct{})}
	runner := instanceRunner(t, testkit.AsStore(st), "instance-a", testkit.EchoModel{}, host.Heartbeat{TTL: time.Second})
	defer close(st.proceed)
	runOn(t, runner, "", "one")
	testkit.Receive(t, "the repair of the release", st.stalled)

	before := st.beats.Load()
	testkit.Eventually(t, "a TTL of renewals beside the repair that hangs", func() bool { return st.beats.Load() > before+3 })
	if runner.Lapsed() {
		t.Fatal("the Instance lapsed while a repair was hanging")
	}
	runOn(t, runner, "", "another Session")
}
