package host_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

var errProviderDown = models.ErrorOf(models.CodeModelFailure, "provider down")

// failing is a Session whose first model call fails with err, or answers with
// none, once release is called, and whose others answer. onCall, set before the
// Runs, is called in each of those with its number, and an error of it is the
// call's.
type failing struct {
	*host.Runner

	id      string
	model   *testkit.FuncModel
	release func()
	onCall  func(call int) error
}

func newFailing(t *testing.T, err error, runTimeout time.Duration, mutate ...func(*host.Config)) *failing {
	t.Helper()
	gate := make(chan struct{})
	f := &failing{release: sync.OnceFunc(func() { close(gate) })}
	f.model = testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) {
		call, failure := f.model.Calls(), err
		if call == 1 {
			<-gate
		} else {
			failure = nil
			if f.onCall != nil {
				failure = f.onCall(call)
			}
		}
		if failure != nil {
			return nil, failure
		}
		return testkit.Text("answer"), nil
	})
	steady := func(cfg *host.Config) { cfg.Heartbeat = steadyLiveness }
	agent := profile.AgentProfile{Name: "a", Model: f.model, RunTimeout: runTimeout}
	f.Runner = newRunnerOn(t, testkit.MemStore(), agent, append([]func(*host.Config){steady}, mutate...)...)
	t.Cleanup(f.release)
	s, createErr := f.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "a"})
	if createErr != nil {
		t.Fatal(createErr)
	}
	f.id = s.ID
	return f
}

// start starts a Run on a goroutine of its own and gives its response.
func (f *failing) start(prompt string) chan host.RunResponse {
	done := make(chan host.RunResponse, 1)
	go func() {
		response, _ := f.Run(context.Background(), host.RunRequest{SessionID: f.id, Prompt: prompt})
		done <- response
	}()
	return done
}

// pauseAndSteer starts a Run, and pauses it under keys and sends it a Steer
// during its model call.
func (f *failing) pauseAndSteer(t *testing.T, keys ...string) (done chan host.RunResponse, run models.RunID) {
	t.Helper()
	ctx := context.Background()
	done = f.start("go")
	testkit.Eventually(t, "a model call", func() bool { return f.model.Calls() == 1 })
	for _, key := range keys {
		state, err := f.PauseSession(ctx, f.id, "", key)
		if err != nil {
			t.Fatal(err)
		}
		run = state.RunID
	}
	if sent, err := f.Send(ctx, host.MessageRequest{SessionID: f.id, Text: "steer"}); err != nil || !sent.Queued {
		t.Fatalf("Send = %+v, %v; want queued", sent, err)
	}
	return done, run
}

// awaitWaiting waits until the Run going waits, and returns how it stands.
func (f *failing) awaitWaiting(t *testing.T) (state core.PauseState) {
	t.Helper()
	testkit.Eventually(t, "the paused Run to wait", func() bool {
		var err error
		state, err = f.PauseState(context.Background(), f.id)
		return err == nil && state.Waiting
	})
	return state
}

// A Run that fails while it is paused leaves its messages to a Run that starts
// paused under the same keys: nothing calls the model until each is released,
// by the ID of the Run it was made on or of the one it holds now.
func TestAPauseHoldsTheRunThatFollows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFailing(t, errProviderDown, 0)
	done, first := f.pauseAndSteer(t, "parent", "user")
	f.release()
	if response := settled(t, done); response.Result.Status != core.RunStatusFailed || response.Result.RunID != first || !models.IsCode(response.Result.Error, models.CodeModelFailure) {
		t.Fatalf("the paused Run = %+v, want %q failed as its model did", response.Result, first)
	}
	state := f.awaitWaiting(t)
	second := state.RunID
	if second == first || !slices.Equal(state.Keys, []string{"parent", "user"}) || f.model.Calls() != 1 {
		t.Fatalf("the Run that follows %q = %+v after %d model calls, want another one paused after 1", first, state, f.model.Calls())
	}
	if got, want := transcriptOf(t, f.Runner, f.id), []string{"user:go", "user:steer"}; !equal(got, want) {
		t.Fatalf("transcript of the waiting Run = %v, want %v", got, want)
	}
	if _, err := f.ResumeSession(ctx, f.id, "", "user"); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("a resume that names no Run = %v, want invalid_argument", err)
	}

	state, err := f.ResumeSession(ctx, f.id, first, "user")
	if err != nil || state.RunID != second || !slices.Equal(state.Keys, []string{"parent"}) || !state.Waiting {
		t.Fatalf("ResumeSession under the ID of the first Run = %+v, %v; want %q held by parent", state, err, second)
	}
	// Once released, a key is that of the Run going: a late resume of the first
	// Run leaves it alone.
	if _, err := f.PauseSession(ctx, f.id, second, "user"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ResumeSession(ctx, f.id, first, "user"); !errors.Is(err, host.ErrNoRun) {
		t.Fatalf("a late resume of the first Run = %v, want ErrNoRun", err)
	}
	for _, key := range []string{"parent", "user"} {
		if f.model.Calls() != 1 {
			t.Fatalf("the model was called with %q still held", key)
		}
		if _, err := f.ResumeSession(ctx, f.id, second, key); err != nil {
			t.Fatal(err)
		}
	}
	testkit.Eventually(t, "every Run to end", func() bool { return f.ActiveRuns() == 0 })
	if response := settled(t, f.start("next")); response.Result.Status != core.RunStatusCompleted {
		t.Fatalf("an unrelated Run = %+v, want completed and not paused", response.Result)
	}
	want := []string{"user:go", "user:steer", "assistant:answer", "user:next", "assistant:answer"}
	if got := transcriptOf(t, f.Runner, f.id); !equal(got, want) || f.model.Calls() != 3 {
		t.Fatalf("after %d model calls the transcript = %v, want %v", f.model.Calls(), got, want)
	}
}

// A Run that follows paused ends as any paused Run does: it is not left going.
func TestAPausedRunThatFollowsIsStopped(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		timeout time.Duration
		stop    func(*failing) error
		want    core.RunStatus
	}{
		"abort":    {0, func(f *failing) error { return f.AbortSession(context.Background(), f.id) }, core.RunStatusCanceled},
		"deadline": {500 * time.Millisecond, func(*failing) error { return nil }, core.RunStatusDeadlineExceeded},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFailing(t, errProviderDown, tc.timeout)
			done, first := f.pauseAndSteer(t, "user")
			f.release()
			settled(t, done)
			if state := f.awaitWaiting(t); state.RunID == first {
				t.Fatalf("no Run followed %q", first)
			}
			if err := tc.stop(f); err != nil {
				t.Fatal(err)
			}
			testkit.Eventually(t, "every Run to end", func() bool { return f.ActiveRuns() == 0 })
			events, err := f.Events(context.Background(), f.id)
			if err != nil {
				t.Fatal(err)
			}
			var last core.RunEnded
			for _, event := range events {
				if ended, ok := event.(core.RunEnded); ok {
					last = ended
				}
			}
			if last.Status != tc.want || f.model.Calls() != 1 {
				t.Fatalf("the Run that followed ended as %q after %d model calls, want %q after 1", last.Status, f.model.Calls(), tc.want)
			}
		})
	}
}

// A Steer that comes while a Run waits on a request nothing shortens is
// answered by the Run that follows, once the user resumes.
func TestASteerOfARefusedPausedRunIsAnswered(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFailing(t, &wire.Error{Overflow: true}, 0)
	done, run := f.pauseAndSteer(t, "user")
	f.release()
	f.awaitWaiting(t)
	if _, err := f.ResumeSession(ctx, f.id, run, "user"); err != nil {
		t.Fatal(err)
	}
	if response := settled(t, done); response.Result.Status != core.RunStatusFailed || !models.IsCode(response.Result.Error, models.CodeContextOverflow) {
		t.Fatalf("the refused Run = %+v, want failed as refused", response.Result)
	}
	testkit.Eventually(t, "every Run to end", func() bool { return f.ActiveRuns() == 0 })
	if want := []string{"user:go", "user:steer", "assistant:answer"}; !equal(transcriptOf(t, f.Runner, f.id), want) || f.model.Calls() != 2 {
		t.Fatalf("after %d model calls the transcript = %v, want %v", f.model.Calls(), transcriptOf(t, f.Runner, f.id), want)
	}
}

// The pause of a Run that nothing follows ends with it: neither a Run that
// failed nor one that was stopped leaves a key to a later Run.
func TestAPauseEndsWithARunThatNothingFollows(t *testing.T) {
	t.Parallel()
	for name, stop := range map[string]bool{"failed": false, "stopped": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f := newFailing(t, errProviderDown, 0)
			var done chan host.RunResponse
			var first models.RunID
			if stop {
				done, first = f.pauseAndSteer(t, "user")
				if err := f.AbortSession(ctx, f.id); err != nil {
					t.Fatal(err)
				}
			} else {
				done = f.start("go")
				testkit.Eventually(t, "a model call", func() bool { return f.model.Calls() == 1 })
				state, err := f.PauseSession(ctx, f.id, "", "user")
				if err != nil {
					t.Fatal(err)
				}
				first = state.RunID
			}
			f.release()
			settled(t, done)
			testkit.Eventually(t, "every Run to end", func() bool { return f.ActiveRuns() == 0 })
			if _, err := f.ResumeSession(ctx, f.id, first, "user"); !errors.Is(err, host.ErrNoRun) {
				t.Fatalf("ResumeSession of the Run that is over = %v, want ErrNoRun", err)
			}
			if response := settled(t, f.start("next")); response.Result.Status != core.RunStatusCompleted || f.model.Calls() != 2 {
				t.Fatalf("the next Run = %+v after %d model calls, want completed and not paused", response.Result, f.model.Calls())
			}
		})
	}
}

// A paused Run whose reply ends it completes, and a message that came too late
// for it starts a Run that is paused as it was.
func TestAPauseOfACompletedRunHoldsTheRunThatFollows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFailing(t, nil, 0)
	hold := newHold()
	f.SetBeforeDetach(hold.hook)
	done := f.start("go")
	testkit.Eventually(t, "a model call", func() bool { return f.model.Calls() == 1 })
	paused, err := f.PauseSession(ctx, f.id, "", "user")
	if err != nil {
		t.Fatal(err)
	}
	f.release()
	waitChan(t, "the Run to settle", hold.reached)
	if sent, err := f.Send(ctx, host.MessageRequest{SessionID: f.id, Text: "late"}); err != nil || !sent.Queued {
		t.Fatalf("Send = %+v, %v; want queued", sent, err)
	}
	close(hold.proceed)
	if response := settled(t, done); response.Result.Status != core.RunStatusCompleted {
		t.Fatalf("the paused Run = %+v, want completed", response.Result)
	}
	state := f.awaitWaiting(t)
	if state.RunID == paused.RunID || !slices.Equal(state.Keys, []string{"user"}) || f.model.Calls() != 1 {
		t.Fatalf("the Run that follows %q = %+v after %d model calls, want paused after 1", paused.RunID, state, f.model.Calls())
	}
	if after, err := f.ResumeSession(ctx, f.id, paused.RunID, "user"); err != nil || after.RunID != state.RunID || len(after.Keys) != 0 {
		t.Fatalf("ResumeSession = %+v, %v; want %q released", after, err, state.RunID)
	}
	testkit.Eventually(t, "every Run to end", func() bool { return f.ActiveRuns() == 0 })
	if want := []string{"user:go", "assistant:answer", "user:late", "assistant:answer"}; !equal(transcriptOf(t, f.Runner, f.id), want) {
		t.Fatalf("transcript = %v, want %v", transcriptOf(t, f.Runner, f.id), want)
	}
}

// Each Run of a chain that fails while it is paused leaves the pause to the
// next, under the key as it was held last: the ID of a Run whose hold was lifted
// has no say any more.
func TestAPauseGoesDownAChainOfRuns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFailing(t, errProviderDown, 0)
	calling, fail := newHold(), errors.New("provider down again")
	f.onCall = func(call int) error {
		if call > 2 {
			return nil
		}
		calling.hook()
		return fail
	}
	done, first := f.pauseAndSteer(t, "user")
	f.release()
	settled(t, done)
	second := f.awaitWaiting(t).RunID
	if _, err := f.ResumeSession(ctx, f.id, first, "user"); err != nil {
		t.Fatal(err)
	}
	waitChan(t, "the second Run to call the model", calling.reached)
	if state, err := f.PauseSession(ctx, f.id, second, "user"); err != nil || state.RunID != second {
		t.Fatalf("PauseSession = %+v, %v", state, err)
	}
	if _, err := f.Send(ctx, host.MessageRequest{SessionID: f.id, Text: "steer 2"}); err != nil {
		t.Fatal(err)
	}
	close(calling.proceed)
	var third core.PauseState
	testkit.Eventually(t, "the third Run to wait", func() bool {
		var err error
		third, err = f.PauseState(ctx, f.id)
		return err == nil && third.Waiting && third.RunID != second
	})
	if !slices.Equal(third.Keys, []string{"user"}) || f.model.Calls() != 2 {
		t.Fatalf("the third Run = %+v after %d model calls, want paused after 2", third, f.model.Calls())
	}
	if _, err := f.ResumeSession(ctx, f.id, first, "user"); !errors.Is(err, host.ErrNoRun) {
		t.Fatalf("a resume by the first Run, whose hold was lifted = %v, want ErrNoRun", err)
	}
	if state, err := f.ResumeSession(ctx, f.id, second, "user"); err != nil || state.RunID != third.RunID || len(state.Keys) != 0 {
		t.Fatalf("ResumeSession by the second Run = %+v, %v; want %q released", state, err, third.RunID)
	}
	testkit.Eventually(t, "every Run to end", func() bool { return f.ActiveRuns() == 0 })
	if want := []string{"user:go", "user:steer", "user:steer 2", "assistant:answer"}; !equal(transcriptOf(t, f.Runner, f.id), want) {
		t.Fatalf("transcript = %v, want %v", transcriptOf(t, f.Runner, f.id), want)
	}
}

// An Interrupt that a settled Run refuses goes to the Run that follows as soon as
// that one takes messages. It does not wait for that Run to end, which a paused
// one does not before its resume.
func TestARefusedInterruptReachesThePausedRunThatFollows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFailing(t, errProviderDown, 0)
	detach, release := newHold(), newHold()
	f.SetBeforeDetach(detach.hook)
	f.SetBeforeRelease(release.hook)
	done, first := f.pauseAndSteer(t, "user")
	f.release()
	waitChan(t, "the Run to settle", detach.reached)
	type answer struct {
		result host.MessageResult
		err    error
	}
	answered := make(chan answer, 1)
	go func() {
		result, err := f.Send(ctx, host.MessageRequest{SessionID: f.id, Kind: host.MessageKindInterrupt, Text: "interrupt"})
		answered <- answer{result, err}
	}()
	// The settled Run refuses the Interrupt without an Event to wait for.
	time.Sleep(20 * time.Millisecond)
	close(detach.proceed)
	waitChan(t, "the Run to be detached", release.reached)
	close(release.proceed)
	settled(t, done)
	select {
	case got := <-answered:
		if got.err != nil || !got.result.Queued {
			t.Fatalf("Send = %+v, %v; want queued", got.result, got.err)
		}
	case <-time.After(5 * time.Second):
		t.Error("the Interrupt waits for the end of the paused Run")
	}
	state := f.awaitWaiting(t)
	if state.RunID == first || f.model.Calls() != 1 {
		t.Fatalf("the Run that follows %q = %+v after %d model calls, want paused after 1", first, state, f.model.Calls())
	}
	if _, err := f.ResumeSession(ctx, f.id, state.RunID, "user"); err != nil {
		t.Fatal(err)
	}
	testkit.Eventually(t, "every Run to end", func() bool { return f.ActiveRuns() == 0 })
	if want := []string{"user:go", "user:steer", "user:interrupt", "assistant:answer"}; !equal(transcriptOf(t, f.Runner, f.id), want) {
		t.Fatalf("transcript = %v, want %v", transcriptOf(t, f.Runner, f.id), want)
	}
}
