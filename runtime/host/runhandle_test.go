package host

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host/internal/runs"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// A live Session is attached a moment before its Run starts. startedSession
// waits for the start, and goes on when the Run settles without one or is over.
func TestStartedSessionWaitsForTheRunToStart(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		change func(*runHandle)
		want   error
	}{
		"started": {func(h *runHandle) { h.begin("run-1") }, nil},
		"settled": {func(h *runHandle) { h.detachLive(mayFollow) }, ErrNoRun},
		"over":    {func(h *runHandle) { h.finish() }, ErrNoRun},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			live, err := core.NewSession(context.Background(), core.WithModel(testkit.EchoModel{}))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = live.Close(context.Background()) }()
			h := newRunHandle("", func() {})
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
		live, err := core.NewSession(ctx, core.WithModel(testkit.EchoModel{}), withInbox(newInbox()))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = live.Close(ctx) })
		return live
	}
	first, second := newLive(), newLive()
	h := newRunHandle("", func() {})
	h.attachLive(first)
	h.begin("run-1")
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
	h.detachLive(mayFollow)
	waits("before the handle is armed again")
	h.follow(func() {})
	waits("before the live Session is there")
	h.attachLive(second)
	waits("before the Run starts")
	h.begin("run-2")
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
			r, err := New(Config{Store: testkit.MemStore(), Profiles: profiles, DefaultAgent: "a"})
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
			testkit.Eventually(t, "the Run that followed to end on a closed Runner", func() bool { return r.ActiveRuns() == 0 })
			if model.Calls() != 1 {
				t.Fatalf("the model was called %d times, want 1", model.Calls())
			}
		})
	}
}

// The keys of a settled Run answer on its handle until the Run that follows
// begins, however long that takes, and end with a handle no Run takes them on.
func TestTheKeysOfASettledRunWaitOnItsHandle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	newLive := func(h *runHandle) *core.Session {
		var live *core.Session
		live, err := core.NewSession(ctx, withInbox(h.inbox), core.WithModel(testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) {
			for _, key := range []string{"user", "parent"} {
				if _, err := live.Pause("", key); err != nil {
					return nil, err
				}
			}
			return nil, errors.New("provider down")
		})))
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
		{"detached", func(h *runHandle) { h.detachLive(mayFollow) }},
		{"armed again", func(h *runHandle) { h.follow(func() {}) }},
		{"attached again", func(h *runHandle) { h.attachLive(newLive(h)) }},
	}
	for last := range steps {
		t.Run(steps[last].name, func(t *testing.T) {
			t.Parallel()
			h := newRunHandle("", func() {})
			live := newLive(h)
			h.attachLive(live)
			result, _ := live.Prompt(ctx, models.UserMessage("go"))
			if result.Status != core.RunStatusFailed {
				t.Fatalf("the Run = %q, want failed", result.Status)
			}
			if err := live.FollowUp(ctx, models.UserMessage("left")); err != nil {
				t.Fatal(err)
			}
			for _, step := range steps[:last+1] {
				step.do(h)
			}
			if _, released := h.inbox.Resume("run-2", "user"); released {
				t.Fatal("another Run released the key")
			}
			if state, released := h.inbox.Resume(result.RunID, "user"); !released || state.RunID != "" {
				t.Fatalf("resume = %+v, %v; want released and the empty state", state, released)
			}
			if _, released := h.inbox.Resume(result.RunID, "user"); released {
				t.Fatal("a second resume released the key again")
			}
			if !h.inbox.Paused() {
				t.Fatal("the handle does not say that the next Run is paused")
			}
			if last < len(steps)-1 && last > 0 {
				h.finish()
				if _, released := h.inbox.Resume(result.RunID, "parent"); released || h.inbox.Paused() {
					t.Fatal("a handle that is over has a key, want its keys gone")
				}
			}
		})
	}
}

// A live Session refuses an Interrupt until its Run begins. The message is
// offered again then, not when the live Session goes with the end of the Run.
func TestAnInterruptWaitsForTheRunToBegin(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		live, err := core.NewSession(ctx, core.WithModel(testkit.EchoModel{}), withInbox(newInbox()))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = live.Close(ctx) }()
		h := newRunHandle("", func() {})
		h.attachLive(live)
		offered := false
		go func() {
			queued, err := sendToRun(ctx, h, MessageRequest{Kind: MessageKindInterrupt}, models.UserMessage("interrupt"))
			if queued || err != nil {
				t.Errorf("queued = %v, err = %v, want a Session with no Run to refuse the Interrupt", queued, err)
			}
			offered = true
		}()
		synctest.Wait()
		if offered {
			t.Fatal("the message is offered again at once, before anything changed")
		}
		h.begin("run-1")
		synctest.Wait()
		if !offered {
			t.Fatal("the message waits past the start of the Run")
		}
	})
}

// Naming the Run to stop and stopping it are one step: a Run that settles
// meanwhile, and is followed by another on its handle, does not get that one
// stopped.
func TestAnAbortByIDNeverStopsTheRunThatFollows(t *testing.T) {
	t.Parallel()
	for range 50000 {
		r := &Runner{runs: runs.New[*runHandle, *warmCopy]()}
		h := newRunHandle("s", func() {})
		if _, _, err := r.runs.Admit(h, "s", runs.Memory[*warmCopy]{}, nil); err != nil {
			t.Fatal(err)
		}
		var ofSecond atomic.Bool
		h.begin("run-1")
		var both sync.WaitGroup
		both.Go(func() { r.stopHere("s", "run-1") })
		both.Go(func() {
			h.markSettled()
			h.follow(func() { ofSecond.Store(true) })
		})
		both.Wait()
		if h.isStopped() || ofSecond.Load() {
			t.Fatal("the abort of the first Run stopped the second")
		}
	}
}

// A message that comes while a handle is made that of the Run that follows finds
// no live Session. The two hold no lock in common, so neither may touch what the
// other writes, which the race detector tells.
func TestAMessageMayMeetTheTurnToTheNextRun(t *testing.T) {
	t.Parallel()
	for range 100 {
		h := newRunHandle("", func() {})
		var both sync.WaitGroup
		both.Go(func() { h.follow(func() {}) })
		both.Go(func() {
			if err := h.send(t.Context(), MessageRequest{}, models.UserMessage("hi")); !errors.Is(err, errRunOver) {
				t.Errorf("send = %v, want %v", err, errRunOver)
			}
		})
		both.Wait()
	}
}

// mayFollow lets a Run follow with whatever messages are left.
func mayFollow() core.DropWhy { return "" }
