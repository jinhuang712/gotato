package host_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// holdBeforeRelease starts a Run and holds it after run_ended, when it takes no
// message any more and still holds the Session.
func holdBeforeRelease(t *testing.T) settledRun {
	t.Helper()
	return holdBeforeReleaseOn(t, memStore())
}

// A message that arrives after run_ended and before the Run releases the
// Session waits for the release and runs in the next Run; it is not busy.
func TestAMessageWhileARunIsEndingRunsInTheNextRun(t *testing.T) {
	t.Parallel()
	held := holdBeforeRelease(t)
	type sent struct {
		result host.MessageResult
		err    error
	}
	answered := make(chan sent, 1)
	go func() {
		result, err := held.runner.Send(context.Background(), host.MessageRequest{SessionID: held.id, Kind: host.MessageKindFollowUp, Text: "again"})
		answered <- sent{result, err}
	}()
	select {
	case got := <-answered:
		t.Fatalf("Send answered before the Run released the Session: %+v, %v", got.result, got.err)
	case <-time.After(50 * time.Millisecond):
	}
	close(held.hold.proceed)
	if first := <-held.done; first.FinalText != "echo: hello" {
		t.Fatalf("first Run = %q", first.FinalText)
	}
	select {
	case got := <-answered:
		if got.err != nil || got.result.Queued || got.result.Run == nil || got.result.Run.FinalText != "echo: again" {
			t.Fatalf("Send = %+v, %v; want a following Run answering \"echo: again\"", got.result, got.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Send never answered")
	}
}

// The wait is bounded by the caller's context.
func TestAMessageWhileARunIsEndingGivesUpWithItsContext(t *testing.T) {
	t.Parallel()
	held := holdBeforeRelease(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, err := held.runner.Send(ctx, host.MessageRequest{SessionID: held.id, Kind: host.MessageKindSteer, Text: "again"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Send = %v; want the context's deadline", err)
	}
	close(held.hold.proceed)
	<-held.done
}

// A Stop in the same window finds no Run to stop, and a notice waits for the
// next Run like any notice between Runs.
func TestAStopAndANoticeWhileARunIsEnding(t *testing.T) {
	t.Parallel()
	held := holdBeforeRelease(t)
	err := held.runner.AbortSession(context.Background(), held.id)
	t.Logf("AbortSession in the window: %v", err)
	if err != nil && !errors.Is(err, host.ErrNoRun) {
		t.Fatalf("AbortSession = %v; want nil or ErrNoRun", err)
	}
	answered := make(chan error, 1)
	go func() {
		_, err := held.runner.Notice(context.Background(), host.NoticeRequest{SessionID: held.id, Kind: "info", Text: "fyi"})
		answered <- err
	}()
	close(held.hold.proceed)
	<-held.done
	if err := <-answered; err != nil {
		t.Fatalf("Notice = %v", err)
	}
}

// AbortRun(first) names a Run that already settled (its end is
// stored, only its save is pending). Its documented answer is ErrNoRun, "already
// stopped". The handle still carries the first Run's ID and its stopped flag
// is never cleared by rearm, so the call succeeds and cancels the Run that
// follows with the messages the first one left.
func TestAbortOfSettledRunMustNotStopTheFollowOnRun(t *testing.T) {
	t.Parallel()
	store := newKindGate(memStore(), core.EventKindSessionReleased)
	releaseHold := store.holds[core.EventKindSessionReleased]
	inFirst, failFirst := make(chan struct{}), make(chan struct{})
	inSecond, leaveSecond := make(chan struct{}), make(chan struct{})
	var model *testkit.FuncModel
	model = testkit.NewFuncModel(func(ctx context.Context, _ models.ModelRequest) (testkit.Script, error) {
		if model.Calls() == 1 {
			close(inFirst)
			<-failFirst
			return nil, errors.New("provider down")
		}
		close(inSecond)
		select {
		case <-leaveSecond:
			return testkit.Text("second"), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	runner := newRunnerOn(t, asStore(store), profile.AgentProfile{Name: "a", Model: model}, noWarm)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "a"})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := runner.SubscribeInstance(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rec := testkit.RecordSubscription(sub)
	go func() { _, _ = runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "one"}) }()
	waitChan(t, "the first model call", inFirst)
	// A message the first Run will not take before it fails: it is left for
	// the Run that follows.
	if r, err := runner.Send(ctx, host.MessageRequest{SessionID: s.ID, Kind: host.MessageKindSteer, Text: "late"}); err != nil || !r.Queued {
		t.Fatalf("Send = %+v, %v", r, err)
	}
	var first models.RunID
	rec.Wait(5*time.Second, func(e core.Event) bool {
		if e.Kind() == core.EventKindRunStarted {
			first = e.Head().RunID
		}
		return first != ""
	})
	close(failFirst)
	waitChan(t, "the first Run's release write", releaseHold.entered)
	// The first Run is settled and its end is stored; only its save is held.
	abortErr := runner.AbortSession(ctx, s.ID, host.AbortRun(first))
	close(releaseHold.proceed)
	if !errors.Is(abortErr, host.ErrNoRun) {
		t.Errorf("AbortRun(settled run) = %v, want ErrNoRun", abortErr)
	}
	waitChan(t, "second model call", inSecond)
	close(leaveSecond)
	deadline := time.Now().Add(5 * time.Second)
	for {
		ended := rec.OfKind(core.EventKindRunEnded)
		if len(ended) >= 2 {
			second, ok := ended[1].(core.RunEnded)
			if !ok {
				t.Fatalf("ended[1] = %T, want core.RunEnded", ended[1])
			}
			if second.Status != core.RunStatusCompleted {
				t.Fatalf("the follow-on Run ended %q, want completed (it was never the target of the abort)", second.Status)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("follow-on Run never ended; kinds %v, model calls %d", rec.Kinds(), model.Calls())
		}
		time.Sleep(5 * time.Millisecond)
	}
}
