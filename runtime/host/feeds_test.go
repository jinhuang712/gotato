package host_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// bulkAgent is an Agent whose first Turn calls a tool many times, so one Run
// stores more Events than a subscriber's buffer holds.
func bulkAgent(name string, calls int) profile.AgentProfile {
	uses := make([]models.ToolCall, calls)
	for i := range uses {
		uses[i] = models.ToolCall{ID: models.ToolCallID(fmt.Sprintf("call-%d", i)), ToolID: "lookup", Arguments: []byte(`{}`)}
	}
	return profile.AgentProfile{
		Name:  name,
		Model: testkit.NewFakeModel(testkit.ToolCalls(uses...), testkit.Text("done")),
		Tools: []models.Tool{testkit.NewFakeTool("lookup", "found")},
	}
}

// recordRange returns the Record's Events numbered from first to last.
func recordRange(t *testing.T, runner *host.Runner, sessionID string, first, last uint64) []core.Event {
	t.Helper()
	stored, err := runner.Events(context.Background(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	var out []core.Event
	for _, event := range stored {
		if n := event.Head().Number; n >= first && n <= last {
			out = append(out, event)
		}
	}
	return out
}

// checkStreamIsRecord fails unless the stored Events of a Run's stream are, in
// kind and number, the Events of the Record from the stream's first one to its
// RunEnded: none missing, none twice, none out of order.
func checkStreamIsRecord(t *testing.T, runner *host.Runner, sessionID string, streamed []core.Event) {
	t.Helper()
	stored := storedOnly(streamed)
	if len(stored) == 0 {
		t.Fatal("the stream carried no stored Event")
	}
	last := stored[len(stored)-1]
	if last.Kind() != core.EventKindRunEnded {
		t.Fatalf("the stream ends with %s, want run_ended", last.Kind())
	}
	first := stored[0].Head().Number
	want := numbered(recordRange(t, runner, sessionID, first, last.Head().Number))
	got := numbered(stored)
	if !slices.Equal(got, want) {
		t.Fatalf("the stream's stored Events differ from the Record's\n got: %v\nwant: %v", got, want)
	}
	for _, event := range streamed {
		if event.Class() == core.EventClassInstance {
			t.Fatalf("the Run's stream carries the Instance Event %s", event.Kind())
		}
	}
}

// settledInRecord waits until the Record holds a run_ended, and fails after
// timeout.
func settledInRecord(t *testing.T, runner *host.Runner, sessionID string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if stored, err := runner.Events(context.Background(), sessionID); err == nil {
			for _, event := range stored {
				if event.Kind() == core.EventKindRunEnded {
					return
				}
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("the Record of %s has no run_ended after %v: the Run waited for its stream", sessionID, timeout)
}

// A subscriber that never reads never slows the Session: the Run settles and
// its Events are all stored while the sink is stuck on its first Event, and
// when the sink goes on it still receives every stored Event once, in order,
// read again from the Record. Only deltas may be missing.
func TestSinkThatNeverReadsDoesNotSlowTheSession(t *testing.T) {
	t.Parallel()
	runner, _ := newRunner(t, bulkAgent("bulk", 400))
	ctx := context.Background()
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "bulk"})
	if err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		result host.RunResponse
		err    error
	}
	gate := make(chan struct{})
	done := make(chan outcome, 1)
	var seen []core.Event
	blocked := true
	go func() {
		result, err := runner.StreamRun(ctx, host.RunRequest{SessionID: s.ID, Prompt: "go"}, func(event core.Event) error {
			if blocked {
				blocked = false
				<-gate
			}
			seen = append(seen, event)
			return nil
		})
		done <- outcome{result, err}
	}()

	// The Run settles, and everything it did is in the Record, while the sink
	// has not taken its first Event.
	settledInRecord(t, runner, s.ID, 10*time.Second)
	select {
	case <-done:
		t.Fatal("StreamRun returned while its sink was still blocked on the first Event")
	default:
	}
	stored, err := runner.Events(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[core.EventKind]int{}
	for _, event := range stored {
		counts[event.Kind()]++
	}
	if counts[core.EventKindToolStarted] != 400 || counts[core.EventKindToolEnded] != 400 || counts[core.EventKindToolResultCommitted] != 400 || counts[core.EventKindRunEnded] != 1 {
		t.Fatalf("the Record is incomplete: %v", counts)
	}

	close(gate)
	var out outcome
	select {
	case out = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("StreamRun did not return after its sink went on")
	}
	if out.err != nil || out.result.Result.Status != core.RunStatusCompleted {
		t.Fatalf("the Run = %+v, %v", out.result.Result, out.err)
	}
	if got := len(storedOnly(seen)); got < 1200 {
		t.Fatalf("the sink received %d stored Events, want all of them", got)
	}
	checkStreamIsRecord(t, runner, s.ID, seen)
}

// A Run's stream numbers its Events as the Record does: for a Run streamed with
// StreamRun, the stored Events the sink saw are, in kind and number, the
// Events of the Record from the Run's first Event to its run_ended.
func TestRunStreamNumbersAreRecordNumbers(t *testing.T) {
	t.Parallel()
	runner, _ := newRunner(t, profile.AgentProfile{Name: "demo", Model: testkit.DemoModel{}, Tools: []models.Tool{testkit.DemoEchoTool()}})
	ctx := context.Background()
	first, err := runner.Run(ctx, host.RunRequest{Prompt: "use-tool"})
	if err != nil {
		t.Fatal(err)
	}
	var firstEnd uint64
	if rcd, err := runner.Record(ctx, first.SessionID); err != nil {
		t.Fatal(err)
	} else {
		for _, event := range rcd.Events {
			if event.Kind() == core.EventKindRunEnded {
				firstEnd = event.Head().Number
			}
		}
	}
	streamed := streamRun(t, ctx, runner, host.RunRequest{SessionID: first.SessionID, Prompt: "use-tool"})
	checkStreamIsRecord(t, runner, first.SessionID, streamed)
	// A number counts the whole Record, not one Run.
	if n := storedOnly(streamed)[0].Head().Number; n <= firstEnd {
		t.Fatalf("the second Run's first Event is numbered %d, but the first Run ended at %d", n, firstEnd)
	}
	// And the numbers are those the store holds.
	all, err := runner.Events(ctx, first.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	after := storedOnly(streamed)[0].Head().Number - 1
	stored := all[slices.IndexFunc(all, func(e core.Event) bool { return e.Head().Number > after }):]
	want := numbered(storedOnly(streamed))
	got := numbered(stored[:len(want)])
	if !slices.Equal(got, want) {
		t.Fatalf("store\n got: %v\nwant: %v", got, want)
	}
}

// StreamSession starts after a number: the later stored Events come first,
// read from the Record, and the live Events of a later Run follow with no gap
// and no duplicate.
func TestStreamSessionCatchesUpThenGoesLive(t *testing.T) {
	t.Parallel()
	runner, _ := newRunner(t)
	ctx := context.Background()
	first, err := runner.Run(ctx, host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	var after uint64
	rcd, err := runner.Record(ctx, first.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range rcd.Events {
		if event.Kind() == core.EventKindRunEnded {
			after = event.Head().Number
		}
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "two"}); err != nil {
		t.Fatal(err)
	}

	sub, err := runner.StreamSession(ctx, first.SessionID, host.StreamFrom{After: after})
	if err != nil {
		t.Fatal(err)
	}
	recorder := testkit.RecordSubscription(sub)
	defer recorder.Close()

	// The second Run's Events arrive from the Record, though no Run is going.
	secondEnd := recordRange(t, runner, first.SessionID, after+1, 1<<62)
	last := secondEnd[len(secondEnd)-1].Head().Number
	if !recorder.Wait(5*time.Second, func(event core.Event) bool { return event.Head().Number == last }) {
		t.Fatalf("the catch-up never reached #%d: %v", last, numbered(recorder.Events()))
	}
	if got, want := numbered(recorder.Events()), numbered(secondEnd); !slices.Equal(got, want) {
		t.Fatalf("catch-up\n got: %v\nwant: %v", got, want)
	}

	// A later Run is live on the same subscription.
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "three"}); err != nil {
		t.Fatal(err)
	}
	all := recordRange(t, runner, first.SessionID, after+1, 1<<62)
	end := all[len(all)-1].Head().Number
	if !recorder.Wait(5*time.Second, func(event core.Event) bool {
		return event.Head().Number == end && event.Class() == core.EventClassStored
	}) {
		t.Fatalf("the live Events never reached #%d: %v", end, numbered(recorder.Events()))
	}
	got := numbered(storedOnly(recorder.Events()))
	if want := numbered(all); !slices.Equal(got, want) {
		t.Fatalf("catch-up then live\n got: %v\nwant: %v", got, want)
	}
}
