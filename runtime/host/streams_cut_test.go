package host_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// A stream that is cut ends at once: the Events queued for it, which the
// client has not read, are not delivered after the cut.
func TestACutStreamEndsAtOnce(t *testing.T) {
	t.Parallel()
	store := &watchedStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	a := recreatedRunner(t, "a", testkit.AsStore(store), -1)
	ctx := context.Background()
	first, err := a.Run(ctx, host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	batchesBefore := store.batches.Load()
	stream, err := a.StreamSession(ctx, first.SessionID, host.StreamFrom{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	// Let the catch-up read the Record, so its Events wait for the client.
	store.waitBatchRead(t, batchesBefore)
	if err := a.DeleteSession(ctx, first.SessionID); err != nil {
		t.Fatal(err)
	}
	read, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	event, err := stream.Next(read)
	if !errors.Is(err, record.ErrNotFound) {
		t.Fatalf("the cut stream gave %v, %v; want not found at once", event, err)
	}
}

// holdStore holds one call of a store, once armed, and says when it is held.
// A held Append has written already: it is held on its way back to the caller.
// A held Load has read already, too. Each kind of call has its own release, so
// that a call is let go by the test that means it, whichever of the two reaches
// its wait first: a goroutine that has said it is held may be slow to wait.
type holdStore struct {
	testkit.StoreParts

	armAppend, armLoad         atomic.Bool
	held                       chan struct{}
	releaseAppend, releaseLoad chan struct{}
}

func newHoldStore(st store.Store) *holdStore {
	return &holdStore{StoreParts: testkit.PartsOf(st), held: make(chan struct{}, 4), releaseAppend: make(chan struct{}), releaseLoad: make(chan struct{})}
}

func (h *holdStore) hold(release <-chan struct{}) {
	h.held <- struct{}{}
	<-release
}

func (h *holdStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, summary record.Header) error {
	err := h.StoreParts.Append(ctx, id, after, entries, summary)
	if err == nil && h.armAppend.CompareAndSwap(true, false) {
		h.hold(h.releaseAppend)
	}
	return err
}

func (h *holdStore) Load(ctx context.Context, id string) (record.Loaded, error) {
	loaded, err := h.StoreParts.Load(ctx, id)
	if err == nil && h.armLoad.CompareAndSwap(true, false) {
		h.hold(h.releaseLoad)
	}
	return loaded, err
}

// cutRace is the two instances of a race to cut streams, and the Session.
type cutRace struct {
	a, b *host.Runner
	held *holdStore
	id   string
}

// cutRaceRunners builds the instance "a", whose store calls the test can hold,
// and the instance "b" on the same store, and runs a Session once on a.
func cutRaceRunners(t *testing.T) cutRace {
	t.Helper()
	held := newHoldStore(testkit.MemStore())
	a := recreatedRunner(t, "a", testkit.AsStore(held), 10*time.Millisecond)
	b := recreatedRunner(t, "b", testkit.AsStore(held), 10*time.Millisecond)
	first, err := a.Run(context.Background(), host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	return cutRace{a: a, b: b, held: held, id: first.SessionID}
}

// notCut fails the test when the stream was cut. Next returns the cut error
// first if there is one; with a canceled context it returns an Event or the
// context's error otherwise.
func notCut(t *testing.T, stream *host.SessionStream) {
	t.Helper()
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := stream.Next(gone); errors.Is(err, host.ErrCannotResume) || errors.Is(err, record.ErrNotFound) {
		t.Fatalf("the stream of the Record created again was cut with %v", err)
	}
}

// cut fails the test unless the stream was cut with cannot_resume.
func cut(t *testing.T, stream *host.SessionStream) {
	t.Helper()
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := stream.Next(gone); !errors.Is(err, host.ErrCannotResume) {
		t.Fatalf("the stream of the Record replaced was not cut, Next returned %v", err)
	}
}

// An open writes its claim, and only then cuts the streams of other Records. If
// the Record is deleted and created again on another instance in between, and a
// client streams the new Record on this instance, that stream is of the newest
// Record, and the open must not cut it.
func TestOpenDoesNotCutAStreamOfANewerRecord(t *testing.T) {
	t.Parallel()
	race := cutRaceRunners(t)
	a, b, held, id := race.a, race.b, race.held, race.id
	ctx := context.Background()

	held.armAppend.Store(true)
	opened := runAside(a, host.RunRequest{SessionID: id, Prompt: "two"})
	<-held.held // a's claim is written, and a has not cut any stream yet

	if err := held.Delete(ctx, id); err != nil { // as an Instance that did not check would
		t.Fatal(err)
	}
	if _, err := b.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", ID: id}); err != nil {
		t.Fatal(err)
	}
	stream, err := a.StreamSession(ctx, id, host.StreamFrom{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()

	close(held.releaseAppend)
	// a's Run ended; its Session was deleted under it.
	if err := <-opened; !models.IsCode(err, models.CodeNotFound) {
		t.Fatalf("the Run of a deleted Session ended with %v, want not_found", err)
	}
	notCut(t, stream)
}

// A stream that read the Record before the open did, but only started after it,
// may be of an older Record: the open reads the Record again to tell, and cuts
// it when the Record has another epoch.
func TestOpenCutsAStreamOfAnOlderRecordThatStartsLate(t *testing.T) {
	t.Parallel()
	race := cutRaceRunners(t)
	a, b, held, id := race.a, race.b, race.held, race.id
	ctx := context.Background()

	// The stream reads the Record, and is held before it starts.
	held.armLoad.Store(true)
	started := openAside(a, id, host.StreamFrom{})
	<-held.held

	if err := held.Delete(ctx, id); err != nil { // as an Instance that did not check would
		t.Fatal(err)
	}
	if _, err := b.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", ID: id}); err != nil {
		t.Fatal(err)
	}

	// An open of the new Record on a writes its claim, and is held.
	held.armAppend.Store(true)
	opened := runAside(a, host.RunRequest{SessionID: id, Prompt: "two"})
	<-held.held

	// The stream goes on and starts, with the epoch it read, before the open cuts.
	held.releaseLoad <- struct{}{}
	got := <-started
	if got.err != nil {
		t.Fatal(got.err)
	}
	defer func() { _ = got.stream.Close() }()

	held.releaseAppend <- struct{}{}
	if err := <-opened; err != nil {
		t.Fatalf("the Run ended with %v", err)
	}
	cut(t, got.stream)
}
