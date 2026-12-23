package core

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// Everything that ends a Run ends a paused one, which runs none of its waiting
// Tools, and leaves the Session ready for a Run that is not paused.
func TestAPausedRunIsEnded(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		end    func(t *testing.T, s *Session, cancel context.CancelFunc)
		status RunStatus
	}{
		"abort":  {func(_ *testing.T, s *Session, _ context.CancelFunc) { s.Abort() }, RunStatusCanceled},
		"cancel": {func(_ *testing.T, _ *Session, cancel context.CancelFunc) { cancel() }, RunStatusCanceled},
		"close": {func(t *testing.T, s *Session, _ context.CancelFunc) {
			t.Helper()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := s.Close(ctx); err != nil {
				t.Errorf("Close with a paused Run = %v", err)
			}
		}, RunStatusCanceled},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			model := hookModelOf(callsScript("first"), finalScript("next"))
			var runs atomic.Int32
			s := newSearchSession(t, model, WithTools(countedTool("first", &runs, nil)))
			model.onCall = func(_ context.Context, call int) error {
				if call == 0 {
					mustPause(t, s, "user")
				}
				return nil
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := goPrompt(ctx, s, "go")
			awaitPaused(t, s)
			tc.end(t, s, cancel)
			if response := awaitRun(t, done); response.result.Status != tc.status || runs.Load() != 0 {
				t.Fatalf("the paused Run settled as %q after %d Tool runs, want %q after none", response.result.Status, runs.Load(), tc.status)
			}
			if state := s.PauseState(); state.RunID != "" || len(state.Keys) != 0 || state.Waiting {
				t.Fatalf("state with no Run = %+v", state)
			}
			if name == "close" {
				return
			}
			completed(t, goPrompt(context.Background(), s, "next"))
		})
	}
}

// A Session that closes during the model call of a paused Run lets the call
// finish, and ends the Run where it would wait.
func TestCloseEndsARunPausedDuringItsModelCall(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{toolCallScript()}, started: make(chan int, 1), gate: make(chan struct{}, 1)}
	tool := &scriptedTool{}
	s := newSearchSession(t, model, WithTools(tool))
	done := goPrompt(context.Background(), s, "go")
	waitForCall(t, model.started, 0)
	mustPause(t, s, "user")
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Close(ended); err == nil {
		t.Fatal("Close returned before the model call finished")
	}
	model.gate <- struct{}{}
	if response := awaitRun(t, done); response.result.Status != RunStatusCanceled || tool.count() != 0 {
		t.Fatalf("the paused Run settled as %q after %d Tool runs, want canceled after none", response.result.Status, tool.count())
	}
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the Session did not close")
	}
}

// The deadline of a Run counts while it is paused.
func TestAPausedRunEndsAtItsDeadline(t *testing.T) {
	t.Parallel()
	model := hookModelOf(callsScript("first"))
	var runs atomic.Int32
	s := newSearchSession(t, model, WithTools(countedTool("first", &runs, nil)))
	model.onCall = func(context.Context, int) error { mustPause(t, s, "user"); return nil }
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if response := awaitRun(t, goPrompt(ctx, s, "go")); response.result.Status != RunStatusDeadlineExceeded || runs.Load() != 0 {
		t.Fatalf("the paused Run settled as %q after %d Tool runs, want deadline_exceeded after none", response.result.Status, runs.Load())
	}
}

// The end of a paused Run wins over a resume that is already there.
func TestTheEndOfAPausedRunWinsOverItsResume(t *testing.T) {
	t.Parallel()
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	expired, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	for name, tc := range map[string]struct {
		ctx   context.Context
		close bool
		want  models.ErrorCode
	}{
		"canceled": {canceled, false, models.CodeCanceled},
		"deadline": {expired, false, models.CodeDeadlineExceeded},
		"closed":   {context.Background(), true, models.CodeCanceled},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSearchSession(t, hookModelOf())
			if tc.close {
				if err := (&run{s: s, ctx: tc.ctx}).awaitResume(); err != nil {
					t.Fatalf("a resumed Run = %v, want it to go on", err)
				}
				if err := s.Close(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			if err := (&run{s: s, ctx: tc.ctx}).awaitResume(); err == nil || err.Code != tc.want {
				t.Fatalf("awaitResume = %v, want %s", err, tc.want)
			}
		})
	}
}

// A Session that closes while its paused Run stores what it did refuses a
// resume from then on, and the Run ends where it would wait.
func TestAResumeAfterCloseIsRefused(t *testing.T) {
	t.Parallel()
	var s *Session
	model := hookModelOf(callsScript("first"), finalScript("unused"))
	journal := &journalTranscript{hold: make(chan struct{}), writing: make(chan struct{}, 1), holdKinds: map[EventKind]bool{EventKindTurnEnded: true}}
	s = newSearchSession(t, model, WithTranscript(journal), WithTools(hookTool{id: "first", hook: func() { mustPause(t, s, "user") }}))
	done := goPrompt(context.Background(), s, "go")
	select {
	case <-journal.writing:
	case <-time.After(5 * time.Second):
		t.Fatal("the paused Run stored nothing")
	}
	run := s.PauseState().RunID
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	_ = s.Close(ended)
	if _, err := s.Resume(run, "user"); !models.IsCode(err, models.CodeSessionClosing) {
		t.Errorf("Resume of a Session that closes = %v, want session_closing", err)
	}
	close(journal.hold)
	if response := awaitRun(t, done); response.result.Status != RunStatusCanceled || model.calls() != 1 {
		t.Fatalf("the Run settled as %q after %d model calls, want canceled after 1", response.result.Status, model.calls())
	}
}

// The deadline of a paused Run says more than the close of its Session, so it is
// the one reported when both are there. A Run that is to end waits no more.
func TestTheDeadlineOfAPausedRunWinsOverTheClose(t *testing.T) {
	t.Parallel()
	expired, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	s := newSearchSession(t, hookModelOf())
	if err := s.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	for ctx, want := range map[context.Context]models.ErrorCode{expired: models.CodeDeadlineExceeded, context.Background(): models.CodeCanceled} {
		paused := &run{s: s, ctx: ctx}
		s.inbox.pause.hold("user")
		if err := paused.awaitResume(); err == nil || err.Code != want {
			t.Errorf("awaitResume = %v, want %s", err, want)
		}
		if s.inbox.pause.waiting {
			t.Error("a Run that is to end still says it waits")
		}
	}
}
