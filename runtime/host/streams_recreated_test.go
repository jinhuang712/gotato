package host_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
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
			build := func(name string) *host.Runner {
				runner, err := host.New(host.Config{
					Store: store, Instance: name, StreamPoll: 10 * time.Millisecond,
					Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}), DefaultAgent: "echo",
				})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = runner.Close(context.Background()) })
				return runner
			}
			a, b := build("a"), build("b")
			other := a
			if where == "on another instance" {
				other = b
			}
			ctx := context.Background()
			first, err := a.Run(ctx, host.RunRequest{Prompt: "one"})
			if err != nil {
				t.Fatal(err)
			}
			id := first.SessionID
			stream, err := a.StreamSession(ctx, id, host.StreamFrom{})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = stream.Close() }()
			readNumbers(t, stream, int(stream.Head))

			createAgain(t, other, id)
			for range 3 {
				if _, err := other.Run(ctx, host.RunRequest{SessionID: id, Prompt: "new"}); err != nil {
					t.Fatal(err)
				}
			}
			read, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			for {
				event, err := stream.Next(read)
				if err != nil {
					if !errors.Is(err, host.ErrCannotResume) && !errors.Is(err, record.ErrNotFound) {
						t.Fatalf("the stream ended with %v, want cannot_resume or not found", err)
					}
					return
				}
				if event.Class() == core.EventClassStored {
					t.Fatalf("the stream delivered Event %d (%s) of the Record created again", event.Head().Number, event.Kind())
				}
			}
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
	ctx := context.Background()
	createAgain(t, runner, id)
	for range 3 {
		if _, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "new"}); err != nil {
			t.Fatal(err)
		}
	}
}

// (a) The Session is deleted and created again on another instance, and the
// Runs come to the instance that holds the stream, before any look in the
// store: opening the new Record ends the stream.
func TestStreamEndsWhenThisInstanceOpensARecordCreatedAgainElsewhere(t *testing.T) {
	t.Parallel()
	store := testkit.MemStore()
	a, b := recreatedRunner(t, "a", store, -1), recreatedRunner(t, "b", store, -1)
	ctx := context.Background()
	first, err := a.Run(ctx, host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	stream, err := a.StreamSession(ctx, first.SessionID, host.StreamFrom{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	readNumbers(t, stream, int(stream.Head))
	if err := b.DeleteSession(ctx, first.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := b.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", ID: first.SessionID}); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err := a.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "new"}); err != nil {
			t.Fatal(err)
		}
	}
	endsWithoutNewEvents(t, stream)
}

// (b) The Record is created again while the stream's look is under way: what
// the look read is checked after the read, so none of it is delivered.
func TestStreamChecksTheEpochAfterTheReadNotBefore(t *testing.T) {
	t.Parallel()
	store := testkit.MemStore()
	gate := newGatedLog(store)
	a, b := recreatedRunner(t, "a", testkit.AsStore(gate), 10*time.Millisecond), recreatedRunner(t, "b", store, -1)
	ctx := context.Background()
	first, err := a.Run(ctx, host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	stream, err := a.StreamSession(ctx, first.SessionID, host.StreamFrom{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	readNumbers(t, stream, int(stream.Head))
	gate.armed.Store(true)
	select {
	case <-gate.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream never looked in the store")
	}
	recreate(t, b, first.SessionID)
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
	a, b := recreatedRunner(t, "a", testkit.AsStore(gate), -1), recreatedRunner(t, "b", store, -1)
	ctx := context.Background()
	first, err := a.Run(ctx, host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	gate.armed.Store(true)
	stream, err := a.StreamSession(ctx, first.SessionID, host.StreamFrom{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	select {
	case <-gate.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the catch-up never read the store")
	}
	if err := b.DeleteSession(ctx, first.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := b.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", ID: first.SessionID}); err != nil {
		t.Fatal(err)
	}
	close(gate.release)
	endsWithoutNewEvents(t, stream)
}

// (d) The Go API's StreamSession ends the same way.
func TestStreamSessionEndsWhenTheSessionIsCreatedAgain(t *testing.T) {
	t.Parallel()
	store := testkit.MemStore()
	a := recreatedRunner(t, "a", store, -1)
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
