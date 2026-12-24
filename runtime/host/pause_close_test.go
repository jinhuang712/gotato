package host_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// Every way to end a Run ends a paused one, and its Session is released.
func TestAPausedRunIsStopped(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		stop      func(t *testing.T, p *pausable)
		reconnect bool
	}{
		"abort": {stop: func(t *testing.T, p *pausable) {
			t.Helper()
			if err := p.AbortSession(context.Background(), p.id); err != nil {
				t.Error(err)
			}
		}},
		"drain": {reconnect: true, stop: func(t *testing.T, p *pausable) {
			t.Helper()
			if err := p.Drain(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("Drain with a paused Run = %v, want its deadline", err)
			}
		}},
		"close": {stop: func(t *testing.T, p *pausable) {
			t.Helper()
			if err := p.Close(context.Background()); err != nil {
				t.Error(err)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newPausable(t, testkit.MemStore(), func(cfg *host.Config) { cfg.DrainTimeout = 30 * time.Millisecond })
			done, _ := p.pauseBeforeTool(t)
			tc.stop(t, p)
			response := settled(t, done)
			if response.Result.Status == core.RunStatusCompleted || p.tool.Calls() != 0 || (response.Reconnect != nil) != tc.reconnect {
				t.Fatalf("the stopped Run = %+v, reconnect %v, after %d Tool runs", response.Result, response.Reconnect, p.tool.Calls())
			}
			if runs := p.ActiveRuns(); runs != 0 {
				t.Fatalf("%d Runs are left", runs)
			}
			if name != "close" && response.Result.Status != core.RunStatusCanceled {
				t.Fatalf("status = %q, want canceled", response.Result.Status)
			}
		})
	}
}

// A Run that saves nothing makes no write that would fail once the Runner is
// closed, so a pause must not hold it then: neither one that comes after the
// close, nor one that comes during it.
func TestNoPauseOutlivesTheRunner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("after", func(t *testing.T) {
		t.Parallel()
		p := newPausable(t, testkit.MemStore())
		done := p.runUnsaved(t)
		if err := p.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if state, err := p.PauseSession(ctx, p.id, "", "user"); !errors.Is(err, host.ErrNoRun) {
			t.Errorf("PauseSession of a closed Runner = %+v, %v; want ErrNoRun", state, err)
		}
		p.release()
		if response := settled(t, done); response.Result.Status != core.RunStatusCompleted {
			t.Fatalf("the Run = %+v, want completed", response.Result)
		}
	})
	t.Run("during", func(t *testing.T) {
		t.Parallel()
		for range 50 {
			p := newPausable(t, testkit.MemStore())
			done := p.runUnsaved(t)
			var both sync.WaitGroup
			both.Go(func() { _, _ = p.PauseSession(ctx, p.id, "", "user") })
			both.Go(func() { _ = p.Close(ctx) })
			both.Wait()
			p.release()
			settled(t, done)
		}
	})
}

// Close stops a paused Run though a message to it is stuck in the store.
func TestCloseDoesNotWaitBehindAStalledMessage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newKindGate(testkit.MemStore(), core.EventKindMessageQueued)
	queued := st.holds[core.EventKindMessageQueued]
	p := newPausable(t, testkit.AsStore(st))
	done, _ := p.pauseBeforeTool(t)
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		_, _ = p.Send(ctx, host.MessageRequest{SessionID: p.id, Text: "steer"})
	}()
	testkit.Receive(t, "the message to be stuck in the store", queued.entered)
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		_ = p.Close(ctx)
	}()
	testkit.Receive(t, "Close to return", closed)
	close(queued.proceed)
	testkit.Receive(t, "Send to return", sent)
	if response := settled(t, done); response.Result.Status == core.RunStatusCompleted || p.tool.Calls() != 0 {
		t.Fatalf("the paused Run = %+v after %d Tool runs, want stopped before its Tool", response.Result, p.tool.Calls())
	}
}

// Once a Runner closes, a paused Run that saves nothing ends where it waits: no
// pause and no resume changes that, whether it comes between the close and the
// stop of the Run, or saw the Runner open right before.
func TestNoCallChangesAPauseOnceTheRunnerCloses(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	calls := map[string]func(*pausable, models.RunID) error{
		"pause": func(p *pausable, _ models.RunID) error {
			_, err := p.PauseSession(ctx, p.id, "", "user")
			return err
		},
		"resume": func(p *pausable, run models.RunID) error {
			_, err := p.ResumeSession(ctx, p.id, run, "user")
			return err
		},
	}
	for name, call := range calls {
		for _, seenOpen := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, seen open=%t", name, seenOpen), func(t *testing.T) {
				t.Parallel()
				p := newPausable(t, testkit.MemStore())
				// A Tool that is let go by mistake ends only with its Run.
				p.tool.Handler = func(ctx context.Context, _ models.ToolUse) (models.ToolResult, error) {
					<-ctx.Done()
					return models.ToolResult{}, ctx.Err()
				}
				done := p.runUnsaved(t)
				var run models.RunID
				if name == "resume" {
					state, err := p.PauseSession(ctx, p.id, "", "user")
					if err != nil {
						t.Fatal(err)
					}
					run = state.RunID
					p.release()
					testkit.Eventually(t, "the paused Run to wait", func() bool { state, _ := p.PauseState(ctx, p.id); return state.Waiting })
				}
				closing, closed := newHold(), make(chan struct{})
				p.SetClosing(closing.hook)
				closeIt := func() {
					go func() { defer close(closed); _ = p.Close(ctx) }()
					<-closing.reached
				}
				if seenOpen {
					p.SetBeforePause(sync.OnceFunc(closeIt))
				} else {
					closeIt()
				}
				if err := call(p, run); !errors.Is(err, host.ErrNoRun) {
					t.Errorf("a call on a Runner that closes = %v, want ErrNoRun", err)
				}
				if p.tool.Calls() != 0 {
					t.Error("the Tool ran once the Runner closed")
				}
				close(closing.proceed)
				testkit.Receive(t, "Close to return", closed)
				if name == "pause" {
					// Nothing pauses the Run, and Close leaves it to its end.
					p.tool.Handler = nil
					p.release()
					if response := settled(t, done); response.Result.Status != core.RunStatusCompleted {
						t.Fatalf("the unpaused Run = %+v, want completed", response.Result)
					}
					return
				}
				p.release()
				if response := settled(t, done); response.Result.Status != core.RunStatusCanceled {
					t.Fatalf("the Run = %+v, want stopped", response.Result)
				}
				if p.tool.Calls() != 0 {
					t.Error("the Tool of the paused Run ran")
				}
			})
		}
	}
	t.Run("duplicate resume on unpaused run", func(t *testing.T) {
		t.Parallel()
		p := newPausable(t, testkit.MemStore())
		done := p.runUnsaved(t)
		state, err := p.PauseState(ctx, p.id)
		if err != nil {
			t.Fatal(err)
		}
		closing, closed := newHold(), make(chan struct{})
		p.SetClosing(closing.hook)
		p.SetBeforePause(sync.OnceFunc(func() {
			go func() { defer close(closed); _ = p.Close(ctx) }()
			<-closing.reached
		}))
		if _, err := p.ResumeSession(ctx, p.id, state.RunID, "user"); !errors.Is(err, host.ErrNoRun) {
			t.Errorf("duplicate resume during Close = %v, want ErrNoRun", err)
		}
		close(closing.proceed)
		testkit.Receive(t, "Close to return", closed)
		p.release()
		if response := settled(t, done); response.Result.Status != core.RunStatusCompleted {
			t.Fatalf("an unpaused Run hit by a late resume during Close = %+v, want completed", response.Result)
		}
	})
}
