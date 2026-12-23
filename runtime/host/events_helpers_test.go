package host_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// instanceRecorder records the Runner's Instance stream from now on.
func instanceRecorder(t *testing.T, runner *host.Runner, options ...core.SubscribeOption) *testkit.EventRecorder {
	t.Helper()
	sub, err := runner.SubscribeInstance(context.Background(), options...)
	if err != nil {
		t.Fatal(err)
	}
	rec := testkit.RecordSubscription(sub)
	t.Cleanup(rec.Close)
	return rec
}

func storedKinds(t *testing.T, st store.Store, id string) []core.EventKind {
	t.Helper()
	events, err := store.StoredEvents(context.Background(), st.Records, id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return testkit.KindsOf(events)
}

func count(kinds []core.EventKind, kind core.EventKind) int {
	n := 0
	for _, k := range kinds {
		if k == kind {
			n++
		}
	}
	return n
}

// awaitUnloads waits for the recorder to have seen n session_unloaded Events,
// which reach it from the Instance's stream, and returns their why.
func awaitUnloads(t *testing.T, rec *testkit.EventRecorder, n int) []string {
	t.Helper()
	testkit.Eventually(t, fmt.Sprintf("%d session_unloaded Events", n), func() bool { return len(unloads(rec)) >= n })
	return unloads(rec)
}

// unloads returns the why of every session_unloaded the recorder has seen.
func unloads(rec *testkit.EventRecorder) []string {
	var out []string
	for _, event := range rec.Events() {
		if unloaded, ok := event.(core.SessionUnloaded); ok {
			out = append(out, string(unloaded.Why))
		}
	}
	return out
}

// claimsOf returns the session_claimed Events of the Record.
func claimsOf(t *testing.T, runner *host.Runner, sessionID string) []core.SessionClaimed {
	t.Helper()
	rcd, err := runner.Record(context.Background(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	var claims []core.SessionClaimed
	for _, event := range rcd.Events {
		if claimed, ok := event.(core.SessionClaimed); ok {
			claims = append(claims, claimed)
		}
	}
	return claims
}

// readNumbers reads count stored Events from a stream and returns their
// numbers, failing if they do not come.
func readNumbers(t *testing.T, stream *host.SessionStream, count int) []uint64 {
	t.Helper()
	var out []uint64
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for len(out) < count {
		event, err := stream.Next(ctx)
		if err != nil {
			t.Fatalf("after %v: %v", out, err)
		}
		if event.Class() == core.EventClassStored {
			out = append(out, event.Head().Number)
		}
	}
	return out
}

func consecutive(from uint64, count int) []uint64 {
	out := make([]uint64, count)
	for i := range out {
		out[i] = from + uint64(i)
	}
	return out
}

// streamOf opens the stream of a Session from its first Event, and closes it
// with the test.
func streamOf(t *testing.T, runner *host.Runner, id string) *host.SessionStream {
	t.Helper()
	stream, err := runner.StreamSession(context.Background(), id, host.StreamFrom{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stream.Close() })
	return stream
}

// caughtUp is a streamOf that has delivered what the Record held as it opened.
func caughtUp(t *testing.T, runner *host.Runner, id string) *host.SessionStream {
	t.Helper()
	stream := streamOf(t, runner, id)
	readNumbers(t, stream, int(stream.Head))
	return stream
}

// endsWithoutNewEvents reads sub until it fails, and fails the test if a
// stored Event comes first or the error is not cannot_resume or not found.
func endsWithoutNewEvents(t *testing.T, sub core.Subscription) {
	t.Helper()
	read, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		event, err := sub.Next(read)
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
}

// storedOnly keeps the Events that have a number in the Record.
func storedOnly(events []core.Event) []core.Event {
	var out []core.Event
	for _, event := range events {
		if event.Class() == core.EventClassStored {
			out = append(out, event)
		}
	}
	return out
}

// numbered renders Events as "kind#number", to compare two lists of them.
func numbered(events []core.Event) []string {
	out := make([]string, len(events))
	for i, event := range events {
		out[i] = fmt.Sprintf("%s#%d", event.Kind(), event.Head().Number)
	}
	return out
}

// streamRun streams the Run of request and returns the Events its sink saw.
func streamRun(t *testing.T, ctx context.Context, runner *host.Runner, request host.RunRequest) []core.Event {
	t.Helper()
	var streamed []core.Event
	_, err := runner.StreamRun(ctx, request, func(event core.Event) error {
		streamed = append(streamed, event)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return streamed
}

// compactions returns why each compaction of a Session ran.
func compactions(t *testing.T, runner *host.Runner, id string) []core.CompactionWhy {
	t.Helper()
	events, err := runner.Events(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var out []core.CompactionWhy
	for _, event := range events {
		if ended, ok := event.(core.CompactionEnded); ok {
			out = append(out, ended.Why)
		}
	}
	return out
}
