package workload_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/host"
)

// The Runtime's goal O5: a failure leaves the Session usable. Every test below
// injects one fault into a Run of a Session that already holds a finished Run,
// through a Runner as a service would, and checks three things: the Record
// keeps every step committed before the fault, the failed Run settles with a
// status and a cause, and the next Run on the healthy Session succeeds with a
// first request that holds the history the store holds.
//
// An instance that dies is TestCrashAtEveryWriteRebuildsTheLastStep (O1),
// and a client that disconnects mid-stream is
// TestStreamDisconnectSettlesAndSavesTheRun (O7), over HTTP.

// TestFailureLeavesTheSessionUsable checks the Runtime's goal O5 fault by
// fault: a provider error (before a reply and mid-reply, on the first call and
// after a tool step), a tool that panics, a tool that hangs until the Run's
// deadline or until the Run is canceled, a store write that fails once, a
// subscriber that stops reading and a stream sink that stops reading. After
// each fault the Run settles, with a cause when the fault failed it
// (wantSettled), the Record keeps the steps committed before it, and the next
// Run on the Session succeeds (wantUsable).
func TestFailureLeavesTheSessionUsable(t *testing.T) {
	t.Run("a provider error", testProviderError)
	t.Run("a tool that panics", testToolPanics)
	t.Run("a tool that hangs", testToolHangs)
	t.Run("a store write that fails once", testStoreWriteFailsOnce)
	t.Run("a subscriber that stops reading", testSubscriberStops)
	t.Run("a stream sink that stops reading", testSinkStops)
}

// testProviderError checks a provider error before a reply and mid-reply, on the first call and after a tool step.
func testProviderError(t *testing.T) {
	for _, tc := range []struct {
		name  string
		fault rigFault
	}{
		{"on the first call", rigFault{model: "error"}},
		{"after a tool step", rigFault{model: "error", afterTool: true}},
		{"mid-reply on the first call", rigFault{model: "midstream"}},
		{"mid-reply after a tool step", rigFault{model: "midstream", afterTool: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := newRig(t)
			id, before := r.seed()
			r.arm(tc.fault)
			res, _ := r.settled(host.RunRequest{SessionID: id, Prompt: "use-tool two"})
			wantSettled(t, res, core.RunStatusFailed)
			r.wantUsable(id, before)
		})
	}
}

// testToolPanics checks a tool that panics.
func testToolPanics(t *testing.T) {
	r, _ := newRig(t)
	id, before := r.seed()
	r.arm(rigFault{tool: "panic"})
	res, _ := r.settled(host.RunRequest{SessionID: id, Prompt: "use-tool two"})
	wantSettled(t, res, "")
	// The panic is a failed tool call the model is told about.
	var failed bool
	for _, m := range r.load(id)[len(before):] {
		if m.ToolResult != nil && m.ToolResult.Status != models.ToolResultStatusOK {
			failed = true
		}
	}
	if !failed && res.Result.Status == core.RunStatusCompleted {
		t.Fatal("the panic left no failed tool result in the Record")
	}
	r.wantUsable(id, before)
}

// testToolHangs checks a tool that hangs until the Run's deadline or until the Run is canceled.
func testToolHangs(t *testing.T) {
	t.Run("until the Run's deadline", func(t *testing.T) {
		r, _ := newRig(t)
		id, before := r.seed()
		r.arm(rigFault{tool: "hang"})
		res, _ := r.settled(host.RunRequest{SessionID: id, Prompt: "use-tool two", Timeout: 100 * time.Millisecond})
		wantSettled(t, res, core.RunStatusDeadlineExceeded)
		r.wantUsable(id, before)
	})
	t.Run("until the Run is canceled", func(t *testing.T) {
		r, _ := newRig(t)
		id, before := r.seed()
		r.arm(rigFault{tool: "hang"})
		_, started := r.current()
		done := make(chan outcome, 1)
		go func() {
			res, err := r.runner.Run(context.Background(), host.RunRequest{SessionID: id, Prompt: "use-tool two"})
			done <- outcome{res, err}
		}()
		select {
		case <-started:
		case <-time.After(10 * time.Second):
			t.Fatal("the tool never started")
		}
		if err := r.runner.AbortSession(context.Background(), id); err != nil {
			t.Fatal(err)
		}
		select {
		case o := <-done:
			wantSettled(t, o.res, core.RunStatusCanceled)
		case <-time.After(10 * time.Second):
			t.Fatal("the Run did not settle after it was canceled")
		}
		r.wantUsable(id, before)
	})
}

// testStoreWriteFailsOnce checks a store write that fails once, at each write
// of a Run in turn.
func testStoreWriteFailsOnce(t *testing.T) {
	// A clean play of the faulted Run counts its writes and keeps the
	// Record after each.
	clean, cleanStore := newRig(t)
	cleanID, _ := clean.seed()
	cleanStore.reset(0)
	if res, err := clean.settled(host.RunRequest{SessionID: cleanID, Prompt: "use-tool two"}); err != nil || res.Result.Status != core.RunStatusCompleted {
		t.Fatalf("a clean Run = %+v, %v", res.Result, err)
	}
	writes, states := cleanStore.writes, cleanStore.states
	if writes < 3 {
		t.Fatalf("a Run made %d writes", writes)
	}
	t.Logf("%d writes in a Run, a failure at each", writes)
	for n := 1; n <= writes; n++ {
		r, store := newRig(t)
		id, before := r.seed()
		store.reset(n)
		res, err := r.settled(host.RunRequest{SessionID: id, Prompt: "use-tool two"})
		wantFailedWriteSettled(t, n, writes, res, err)
		r.wantRecordAfterFailedWrite(id, n, before, states)
		r.wantUsable(id, before)
	}
}

// wantFailedWriteSettled checks how a Run settled when write n of writes
// failed.
func wantFailedWriteSettled(t *testing.T, n, writes int, res host.RunResponse, err error) {
	t.Helper()
	// The last write only releases the Session: every fact of the Run is
	// stored, so that Run completes. A failure of any earlier write does not.
	if releaseOnly := n == writes; releaseOnly != (err == nil && res.Result.Status == core.RunStatusCompleted) {
		t.Fatalf("write %d failed: the Run settled as %q with %v", n, res.Result.Status, err)
	}
	// completed never carries an error: a Run whose reply or end was
	// not written settles as failed, and says why.
	if err != nil && res.Result.Status == core.RunStatusCompleted {
		t.Fatalf("write %d failed: the Run says completed and returns %v", n, err)
	}
	if res.Result.Status == core.RunStatusFailed && !errors.Is(err, host.ErrNotPersisted) {
		t.Fatalf("write %d failed: failed with err = %v, want ErrNotPersisted", n, err)
	}
	if res.Result.Status == "" {
		// A Run refused before it started has no result, and says why.
		if err == nil {
			t.Fatalf("write %d failed: the Run returned neither a result nor an error", n)
		}
	} else {
		wantSettled(t, res, "")
	}
}

// wantRecordAfterFailedWrite checks the Record of Session id after write n
// failed: states holds the Messages after each write of the clean Run.
func (r *rig) wantRecordAfterFailedWrite(id string, n int, before []models.Message, states [][]models.Message) {
	t := r.t
	t.Helper()
	// The Record holds what the write before the failed one left,
	// and nothing the clean Run would not have written.
	held := before
	if n > 1 {
		held = states[n-2]
	}
	// Opening a Session answers a tool call left open with a repair
	// Message that is not stored; it is not a step of the Run.
	got, held, final := unrepaired(r.load(id)), unrepaired(held), unrepaired(states[len(states)-1])
	if len(got) < len(held) || reftasks.Shape(got[:len(held)]) != reftasks.Shape(held) {
		t.Fatalf("write %d failed: the Record holds\n%s\nwant it to start with\n%s", n, reftasks.Shape(got), reftasks.Shape(held))
	}
	if len(got) > len(final) || reftasks.Shape(got) != reftasks.Shape(final[:len(got)]) {
		t.Fatalf("write %d failed: the Record holds\n%s\nwhich the clean Run never wrote", n, reftasks.Shape(got))
	}
}

// testSubscriberStops checks a subscriber that stops reading.
func testSubscriberStops(t *testing.T) {
	r, _ := newRig(t)
	ctx := context.Background()
	id, before := r.seed()
	instance, err := r.runner.SubscribeInstance(ctx, core.SubscribeBuffer(1))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = instance.Close() })
	stream, err := r.runner.StreamSession(ctx, id, host.StreamFrom{After: 0})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stream.Close() })
	res, err := r.settled(host.RunRequest{SessionID: id, Prompt: "use-tool two"})
	if err != nil || res.Result.Status != core.RunStatusCompleted {
		t.Fatalf("a Run with a stalled subscriber = %+v, %v", res.Result, err)
	}
	if got := r.load(id); len(got) != len(before)+4 {
		t.Fatalf("the Run left %d new Messages, want 4:\n%s", len(got)-len(before), reftasks.Shape(got))
	}
	r.wantUsable(id, before)
}

// testSinkStops checks a stream sink that stops reading.
func testSinkStops(t *testing.T) {
	r, _ := newRig(t)
	ctx := context.Background()
	id, before := r.seed()
	release := make(chan struct{})
	got := make(chan struct{})
	var once sync.Once
	finished := make(chan error, 1)
	go func() {
		_, err := r.runner.StreamRun(ctx, host.RunRequest{SessionID: id, Prompt: "use-tool two"}, func(core.Event) error {
			once.Do(func() { close(got) })
			<-release
			return nil
		})
		finished <- err
	}()
	select {
	case <-got:
	case <-time.After(10 * time.Second):
		t.Fatal("the sink got no Event")
	}
	// The sink is stuck; the Run must still settle and be saved.
	settled := testkit.Within(testkit.HangLimit, func() bool {
		view, err := r.runner.Record(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return len(view.Runs) == 2 && view.Runs[1].Status == core.RunStatusCompleted
	})
	close(release)
	if !settled {
		t.Fatal("the Run waited for a sink that stopped reading")
	}
	if err := <-finished; err != nil {
		t.Fatalf("StreamRun: %v", err)
	}
	r.wantUsable(id, before)
}

// An embedding service, such as a chat bot, calls a Runner in process and never
// meets HTTP. These tests read only what that caller gets back: the
// error and the RunResult.
