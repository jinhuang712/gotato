package host_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/store"
)

// A stream that is open while its Session is deleted and created again under
// the same ID must not go on with the new Record's Events under the old
// numbers: it ends with an error, whichever instance deleted the Session.
func TestOpenStreamEndsWhenItsSessionIsCreatedAgain(t *testing.T) {
	t.Parallel()
	for _, where := range []string{"on the same instance", "on another instance"} {
		t.Run(where, func(t *testing.T) {
			store := testkit.MemStore()
			a, b := streamingRunner(t, "a", store, 10*time.Millisecond), streamingRunner(t, "b", store, 10*time.Millisecond)
			other := a
			if where == "on another instance" {
				other = b
			}
			id := runOn(t, a, "", "one").SessionID
			stream := caughtUp(t, a, id)
			recreate(t, other, id)
			endsWithoutNewEvents(t, stream)
		})
	}
}

// gatedLog holds the next Log call, once armed, until it is released, and says
// when the call has started.
type gatedLog struct {
	testkit.StoreParts

	armed   atomic.Bool
	entered chan struct{}
	release chan struct{}
}

func newGatedLog(st store.Store) *gatedLog {
	return &gatedLog{StoreParts: testkit.PartsOf(st), entered: make(chan struct{}, 4), release: make(chan struct{})}
}

func (g *gatedLog) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	if g.armed.CompareAndSwap(true, false) {
		g.entered <- struct{}{}
		select {
		case <-g.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return g.StoreParts.Log(ctx, id, after, limit)
}

// createAgain deletes a Session on runner and creates one under its ID.
func createAgain(t *testing.T, runner *host.Runner, id string) {
	t.Helper()
	ctx := context.Background()
	if err := runner.DeleteSession(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", ID: id}); err != nil {
		t.Fatal(err)
	}
}

// recreate deletes a Session and creates it again under its ID, and runs it
// three times, on runner.
func recreate(t *testing.T, runner *host.Runner, id string) {
	t.Helper()
	createAgain(t, runner, id)
	for range 3 {
		runOn(t, runner, id, "new")
	}
}

// (a) The Session is deleted and created again on another instance, and the
// Runs come to the instance that holds the stream, before any look in the
// store: opening the new Record ends the stream.
func TestStreamEndsWhenThisInstanceOpensARecordCreatedAgainElsewhere(t *testing.T) {
	t.Parallel()
	store := testkit.MemStore()
	a, b := streamingRunner(t, "a", store, -1), streamingRunner(t, "b", store, -1)
	id := runOn(t, a, "", "one").SessionID
	stream := caughtUp(t, a, id)
	createAgain(t, b, id)
	for range 3 {
		runOn(t, a, id, "new")
	}
	endsWithoutNewEvents(t, stream)
}

// (b) The Record is created again while the stream's look is under way: what
// the look read is checked after the read, so none of it is delivered.
func TestStreamChecksTheEpochAfterTheReadNotBefore(t *testing.T) {
	t.Parallel()
	store := testkit.MemStore()
	gate := newGatedLog(store)
	a, b := streamingRunner(t, "a", testkit.AsStore(gate), 10*time.Millisecond), streamingRunner(t, "b", store, -1)
	id := runOn(t, a, "", "one").SessionID
	stream := caughtUp(t, a, id)
	gate.armed.Store(true)
	select {
	case <-gate.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream never looked in the store")
	}
	recreate(t, b, id)
	close(gate.release)
	endsWithoutNewEvents(t, stream)
}

// (c) The Session is deleted and created again on another instance while the
// stream's first catch-up is reading: what the catch-up read is checked after
// the read, as a look's is, so none of it is delivered. (A cut on this
// instance is TestACutStreamEndsAtOnce.)
func TestFirstCatchUpChecksTheEpochAfterItsRead(t *testing.T) {
	t.Parallel()
	store := testkit.MemStore()
	gate := newGatedLog(store)
	a, b := streamingRunner(t, "a", testkit.AsStore(gate), -1), streamingRunner(t, "b", store, -1)
	id := runOn(t, a, "", "one").SessionID
	gate.armed.Store(true)
	stream := streamOf(t, a, id)
	select {
	case <-gate.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the catch-up never read the store")
	}
	createAgain(t, b, id)
	close(gate.release)
	endsWithoutNewEvents(t, stream)
}

// (d) The Go API's StreamSession ends the same way.
func TestStreamSessionEndsWhenTheSessionIsCreatedAgain(t *testing.T) {
	t.Parallel()
	store := testkit.MemStore()
	a := streamingRunner(t, "a", store, -1)
	ctx := context.Background()
	first, err := a.Run(ctx, host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := a.Record(ctx, first.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	sub, err := a.StreamSession(ctx, first.SessionID, host.StreamFrom{After: rec.Seq})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	recreate(t, a, first.SessionID)
	endsWithoutNewEvents(t, sub)
}
