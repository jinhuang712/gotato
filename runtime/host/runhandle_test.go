package host

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host/internal/runs"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// A live Session is attached a moment before its Run starts. startedSession
// waits for the start, and goes on when the Run settles without one or is over.
func TestStartedSessionWaitsForTheRunToStart(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		change func(*runHandle)
		want   error
	}{
		"started": {func(h *runHandle) { h.attachRunID("run-1") }, nil},
		"settled": {func(h *runHandle) { h.detachLive(func([]core.Queued) bool { return false }) }, ErrNoRun},
		"over":    {func(h *runHandle) { h.liveMu.Lock(); h.live = nil; h.liveMu.Unlock(); close(h.over) }, ErrNoRun},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			live, err := core.NewSession(context.Background(), core.WithModel(testkit.EchoModel{}))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = live.Close(context.Background()) }()
			h := &runHandle{ready: newLatch(), begun: newLatch(), over: make(chan struct{})}
			h.attachLive(live)
			short, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
			defer cancel()
			if _, err := h.startedSession(short); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("before the Run started = %v, want the deadline of ctx", err)
			}
			tc.change(h)
			ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
			defer stop()
			if got, err := h.startedSession(ctx); !errors.Is(err, tc.want) || (err == nil && got != live) {
				t.Fatalf("startedSession = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

// Between two Runs of one handle startedSession waits for the second to start:
// it answers neither that no Run is going, nor the live Session of a Run that
// has not started.
func TestStartedSessionWaitsForTheRunThatFollows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	newLive := func() *core.Session {
		live, err := core.NewSession(ctx, core.WithModel(testkit.EchoModel{}), withQueueHandoff())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = live.Close(ctx) })
		return live
	}
	first, second := newLive(), newLive()
	h := &runHandle{ready: newLatch(), begun: newLatch(), over: make(chan struct{})}
	h.attachLive(first)
	h.attachRunID("run-1")
	if err := first.FollowUp(ctx, models.UserMessage("left")); err != nil {
		t.Fatal(err)
	}
	waits := func(when string) {
		t.Helper()
		short, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
		defer cancel()
		if live, err := h.startedSession(short); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: startedSession = %p, %v; want the deadline of ctx", when, live, err)
		}
	}
	h.detachLive(func([]core.Queued) bool { return true })
	waits("before the handle is armed again")
	(*Runner)(nil).rearm(h, func() {})
	waits("before the live Session is there")
	h.attachLive(second)
	waits("before the Run starts")
	h.attachRunID("run-2")
	if live, err := h.startedSession(ctx); err != nil || live != second {
		t.Fatalf("startedSession = %p, %v; want the second live Session %p", live, err, second)
	}
}

// Close looks for paused Runs once. A Run that is to follow a paused one, and
// that Close found between the two or could not find, is stopped and does not
// wait for a resume that never comes.
func TestAPausedRunThatFollowsEndsWithTheRunner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, closing := range map[string]func(*Runner){
		"found between the Runs": func(r *Runner) { _ = r.Close(ctx) },
		"missed":                 func(r *Runner) { r.closed.Store(true) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var model *testkit.FuncModel
			calling, gate := make(chan struct{}), make(chan struct{})
			model = testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) {
				if model.Calls() == 1 {
					close(calling)
					<-gate
					return nil, errors.New("provider down")
				}
				return testkit.Text("answer"), nil
			})
			profiles := profile.NewRegistry(nil)
			if err := profiles.RegisterAgentProfileInline(profile.AgentProfile{Name: "a", Model: model}); err != nil {
				t.Fatal(err)
			}
			memory := store.NewMemoryStore()
			r, err := New(Config{Store: store.Store{Records: memory, Liveness: memory}, Profiles: profiles, DefaultAgent: "a"})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = r.Close(ctx) })
			r.SetBeforeRelease(sync.OnceFunc(func() { closing(r) }))
			s, err := r.CreateSession(ctx, CreateSessionRequest{Agent: "a"})
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				_, _ = r.Run(ctx, RunRequest{SessionID: s.ID, Prompt: "go"})
			}()
			<-calling
			if _, err := r.PauseSession(ctx, s.ID, "", "user"); err != nil {
				t.Fatal(err)
			}
			if _, err := r.Send(ctx, MessageRequest{SessionID: s.ID, Text: "steer"}); err != nil {
				t.Fatal(err)
			}
			close(gate)
			<-done
			for deadline := time.Now().Add(5 * time.Second); r.ActiveRuns() != 0; time.Sleep(time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("the Run that followed waits on a closed Runner")
				}
			}
			if model.Calls() != 1 {
				t.Fatalf("the model was called %d times, want 1", model.Calls())
			}
		})
	}
}

// The keys of a settled Run are on its handle until the live Session of the next
// takes them, however long that takes, and end with a handle no Run takes them on.
func TestTheKeysOfASettledRunWaitOnItsHandle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	newLive := func() *core.Session {
		live, err := core.NewSession(ctx, core.WithModel(testkit.EchoModel{}), withQueueHandoff())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = live.Close(ctx) })
		return live
	}
	steps := []struct {
		name string
		do   func(*runHandle)
	}{
		{"still attached", func(*runHandle) {}},
		{"detached", func(h *runHandle) { h.detachLive(func([]core.Queued) bool { return true }) }},
		{"messages taken", func(h *runHandle) { h.takeNext() }},
		{"armed again", func(h *runHandle) { (*Runner)(nil).rearm(h, func() {}) }},
		{"attached again", func(h *runHandle) { h.attachLive(newLive()) }},
	}
	for last := range steps {
		t.Run(steps[last].name, func(t *testing.T) {
			t.Parallel()
			h := &runHandle{ready: newLatch(), begun: newLatch(), over: make(chan struct{})}
			live := newLive()
			h.attachLive(live)
			h.attachRunID("run-1")
			// No Run begins, so the Session hands on what it was given.
			seedPause(live, heldKeys{"user": {"run-1": {}}, "parent": {"run-1": {}}})
			if err := live.FollowUp(ctx, models.UserMessage("left")); err != nil {
				t.Fatal(err)
			}
			for _, step := range steps[:last+1] {
				step.do(h)
			}
			if _, err := h.resumeUnder("run-2", "user", func() error { return nil }, func() {}); !gone(err) {
				t.Fatalf("resume by another Run = %v, want refused", err)
			}
			if state, err := h.resumeUnder("run-1", "user", func() error { return nil }, func() {}); err != nil || state.RunID != "" {
				t.Fatalf("resume = %+v, %v; want released and the empty state", state, err)
			}
			if _, err := h.resumeUnder("run-1", "user", func() error { return nil }, func() {}); !gone(err) {
				t.Fatalf("a second resume = %v, want refused", err)
			}
			if last < len(steps)-1 && last > 0 {
				if !h.paused() {
					t.Fatal("the handle does not say that the next Run is paused")
				}
				h.finish()
				if _, err := h.resumeUnder("run-1", "parent", func() error { return nil }, func() {}); !gone(err) || h.paused() {
					t.Fatalf("resume on a handle that is over = %v, want its keys gone", err)
				}
			}
		})
	}
}

// A live Session refuses an Interrupt until its Run begins. The message is
// offered again then, not when the live Session goes with the end of the Run.
func TestAnInterruptWaitsForTheRunToBegin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	live, err := core.NewSession(ctx, core.WithModel(testkit.EchoModel{}), withQueueHandoff())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = live.Close(ctx) })
	h := &runHandle{ready: newLatch(), begun: newLatch(), over: make(chan struct{})}
	h.attachLive(live)
	offered := make(chan error, 1)
	go func() {
		queued, err := sendToRun(ctx, h, MessageRequest{Kind: MessageKindInterrupt}, models.UserMessage("interrupt"))
		if queued {
			t.Error("a Session with no Run took an Interrupt")
		}
		offered <- err
	}()
	select {
	case err := <-offered:
		t.Fatalf("the message is offered again at once (%v), before anything changed", err)
	case <-time.After(20 * time.Millisecond):
	}
	h.attachRunID("run-1")
	select {
	case err := <-offered:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the message waits past the start of the Run")
	}
}

// Naming the Run to stop and stopping it are one step: a Run that settles
// meanwhile, and is followed by another on its handle, does not get that one
// stopped.
func TestAnAbortByIDNeverStopsTheRunThatFollows(t *testing.T) {
	t.Parallel()
	for range 50000 {
		r := &Runner{runs: runs.New[*runHandle, *warmCopy]()}
		h := &runHandle{sessionID: "s", ready: newLatch(), begun: newLatch(), over: make(chan struct{})}
		if _, _, err := r.runs.Admit(h, "s", runs.Memory[*warmCopy]{}, nil); err != nil {
			t.Fatal(err)
		}
		var ofSecond atomic.Bool
		h.attachRunID("run-1")
		h.attachAbort(func() {})
		var both sync.WaitGroup
		both.Go(func() { r.abortSession("s", "run-1") })
		both.Go(func() {
			h.markSettled()
			r.rearm(h, func() { ofSecond.Store(true) })
		})
		both.Wait()
		if h.isStopped() || ofSecond.Load() {
			t.Fatal("the abort of the first Run stopped the second")
		}
	}
}
