package core

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// Each key holds the Run on its own: the Run goes on when the last goes.
func TestEachPauseKeyHoldsTheRunOnItsOwn(t *testing.T) {
	t.Parallel()
	model := hookModelOf(callsScript("first"), finalScript("done"))
	var runs atomic.Int32
	s := newSearchSession(t, model, WithTools(countedTool("first", &runs, nil)))
	model.onCall = func(_ context.Context, call int) error {
		if call == 0 {
			mustPause(t, s, "parent")
		}
		return nil
	}
	done := goPrompt(context.Background(), s, "go")
	run := awaitPaused(t, s).RunID
	mustPause(t, s, "user")
	if state := mustPause(t, s, "user"); !state.Waiting || !slices.Equal(state.Keys, []string{"parent", "user"}) {
		t.Fatalf("state under two keys = %+v", state)
	}
	for _, key := range []string{"parent", "parent", "nobody"} {
		if state := mustResume(t, s, run, key); !state.Waiting || !slices.Equal(state.Keys, []string{"user"}) {
			t.Fatalf("state after Resume(%q) = %+v, want still held by user", key, state)
		}
	}
	if runs.Load() != 0 {
		t.Fatal("the Tool ran while a key was held")
	}
	mustResume(t, s, run, "user")
	completed(t, done)
}

// A pause and a resume are for one Run: neither is kept for a Run to come, and
// a resume that comes late leaves the pause of the next Run alone.
func TestAPauseBelongsToOneRun(t *testing.T) {
	t.Parallel()
	model := hookModelOf(finalScript("one"), callsScript("first"), finalScript("two"))
	var runs atomic.Int32
	s := newSearchSession(t, model, WithTools(countedTool("first", &runs, nil)))
	if _, err := s.Pause("", "user"); !models.IsCode(err, models.CodeInvalidState) {
		t.Fatalf("Pause with no Run = %v, want invalid_state", err)
	}
	// The final reply ends the Run though it is paused.
	model.onCall = func(_ context.Context, call int) error {
		if call < 2 {
			mustPause(t, s, "user")
		}
		return nil
	}
	first := completed(t, goPrompt(context.Background(), s, "one")).RunID
	if _, err := s.Pause(first, "user"); !models.IsCode(err, models.CodeInvalidState) {
		t.Fatalf("Pause of a Run that is over = %v, want invalid_state", err)
	}

	done := goPrompt(context.Background(), s, "two")
	second := awaitPaused(t, s).RunID
	for _, late := range []func(models.RunID, string) (PauseState, error){s.Resume, s.Pause} {
		if _, err := late(first, "user"); !models.IsCode(err, models.CodeInvalidState) {
			t.Fatalf("a late call for the first Run = %v, want invalid_state", err)
		}
	}
	for _, tc := range []struct {
		call func(models.RunID, string) (PauseState, error)
		run  models.RunID
		key  string
	}{{s.Resume, "", "user"}, {s.Pause, second, ""}} {
		if _, err := tc.call(tc.run, tc.key); !models.IsCode(err, models.CodeInvalidArgument) {
			t.Fatalf("a call for run %q under key %q = %v, want invalid_argument", tc.run, tc.key, err)
		}
	}
	if state := s.PauseState(); !state.Waiting || state.RunID != second || !slices.Equal(state.Keys, []string{"user"}) {
		t.Fatalf("the second Run is %+v, want still paused", state)
	}
	mustResume(t, s, second, "user")
	completed(t, done)
}

// Callers pause and resume a Run from many goroutines, each under its own key.
// Once every key is released the Run completes: no wakeup is lost.
func TestPausesFromManyGoroutines(t *testing.T) {
	t.Parallel()
	const turns, callers, pauses = 20, 4, 200
	scripts := make([][]models.ModelEvent, 0, turns+1)
	for range turns {
		scripts = append(scripts, callsScript("first", "second"))
	}
	model := hookModelOf(append(scripts, finalScript("done"))...)
	var s *Session
	started := make(chan models.RunID, 1)
	s = newSearchSession(t, model, WithTools(hookTool{id: "first"}, hookTool{id: "second"}), withRunStart(func(models.RunID) {
		started <- mustPause(t, s, "start").RunID
	}))
	done := goPrompt(context.Background(), s, "go")
	run := <-started
	var group sync.WaitGroup
	for i := range callers {
		group.Go(func() {
			for range pauses {
				key := strconv.Itoa(i)
				if _, err := s.Pause(run, key); err != nil {
					return // the Run is over
				}
				s.PauseState()
				_, _ = s.Resume(run, key)
			}
		})
	}
	mustResume(t, s, run, "start")
	group.Wait()
	if result := completed(t, done); result.RunID != run || result.Metrics.Turns != turns+1 || result.Metrics.ToolCalls != 2*turns {
		t.Fatalf("Run %q took %d Turns and %d Tool calls, want %q, %d and %d", result.RunID, result.Metrics.Turns, result.Metrics.ToolCalls, run, turns+1, 2*turns)
	}
}

// failsPaused is a Session that keeps its queues, whose first Run is paused
// under keys during its model call, and then fails.
func failsPaused(t *testing.T, keys []string, options ...SessionOption) (s *Session, run models.RunID) {
	t.Helper()
	model := hookModelOf(finalScript("unused"), finalScript("next"))
	model.onCall = func(_ context.Context, call int) error {
		if call > 0 {
			return nil
		}
		for _, key := range keys {
			run = mustPause(t, s, key).RunID
		}
		return errors.New("provider down")
	}
	s = newSearchSession(t, model, options...)
	if response := awaitRun(t, goPrompt(context.Background(), s, "go")); response.result.Status != RunStatusFailed {
		t.Fatalf("the Run = %q, want failed", response.result.Status)
	}
	return s, run
}

// The keys of a paused Run go through each Run that follows, and answer to the
// ID of each Run they held until they are released once.
func TestThePauseGoesThroughEachRunThatFollows(t *testing.T) {
	t.Parallel()
	waits := &inbox{}
	s, first := failsPaused(t, []string{"a", "b", "c"}, withInbox(waits))
	// Between two Runs a key is released by the ID of the Run that is over.
	if state, err := s.Resume(first, "c"); err != nil || state.RunID != "" || len(state.Keys) != 0 {
		t.Fatalf("Resume between two Runs = %+v, %v; want the zero state", state, err)
	}
	if _, err := s.Resume(first, "c"); !models.IsCode(err, models.CodeInvalidState) {
		t.Fatalf("a second Resume between two Runs = %v, want invalid_state", err)
	}

	// The second Run fails before it waits.
	var second models.RunID
	s = newSearchSession(t, hookModelOf(), withInbox(waits), withRunStart(func(run models.RunID) {
		second = run
		panic("no start")
	}))
	if response := awaitRun(t, goPrompt(context.Background(), s, "second")); response.result.Status != RunStatusFailed {
		t.Fatalf("the second Run = %q, want failed", response.result.Status)
	}

	model := hookModelOf(finalScript("done"), finalScript("next"))
	s = newSearchSession(t, model, withInbox(waits))
	done := goPrompt(context.Background(), s, "third")
	state := awaitPaused(t, s)
	third := state.RunID
	if !slices.Equal(state.Keys, []string{"a", "b"}) || model.calls() != 0 {
		t.Fatalf("the third Run = %+v after %d model calls, want held by a and b after none", state, model.calls())
	}
	// Pausing under a held key changes nothing: it still answers to the first Run.
	mustPause(t, s, "a")
	mustResume(t, s, first, "a")
	mustPause(t, s, "a")
	for _, over := range []models.RunID{first, second} {
		if _, err := s.Resume(over, "a"); !models.IsCode(err, models.CodeInvalidState) {
			t.Fatalf("Resume of a key of the third Run by %q = %v, want invalid_state", over, err)
		}
	}
	if state := mustResume(t, s, second, "b"); !state.Waiting || !slices.Equal(state.Keys, []string{"a"}) {
		t.Fatalf("state = %+v, want held by a", state)
	}
	mustResume(t, s, third, "a")
	completed(t, done)
	completed(t, goPrompt(context.Background(), s, "next"))
}

// The keys a Run left are for the Run its host starts with its messages: they
// go when there is none to start, and hold no other Run.
func TestAPauseIsNotLeftToAnotherRun(t *testing.T) {
	t.Parallel()
	keys := []string{"user"}
	t.Run("no host", func(t *testing.T) {
		t.Parallel()
		s, _ := failsPaused(t, keys)
		if s.inbox.Paused() {
			t.Fatalf("a Run of a Session with no host left %v", s.inbox.pause.keys)
		}
		completed(t, goPrompt(context.Background(), s, "next"))
	})
	t.Run("no message", func(t *testing.T) {
		t.Parallel()
		waits := &inbox{}
		s, _ := failsPaused(t, keys, withInbox(waits))
		if s.settleInbox("") || waits.Paused() {
			t.Fatalf("a Run that left no message left %v", waits.pause.keys)
		}
		s = newSearchSession(t, hookModelOf(finalScript("next")), withInbox(waits))
		completed(t, goPrompt(context.Background(), s, "next"))
		if waits.Paused() {
			t.Fatalf("the next Run left %v", waits.pause.keys)
		}
	})
	t.Run("messages dropped", func(t *testing.T) {
		t.Parallel()
		waits := &inbox{}
		s, _ := failsPaused(t, keys, withInbox(waits))
		if err := s.Steer(context.Background(), models.UserMessage("left")); err != nil {
			t.Fatal(err)
		}
		if s.settleInbox(DropWhyDraining) || waits.Paused() {
			t.Fatalf("a Run that none may follow left %v", waits.pause.keys)
		}
	})
	t.Run("stopped", func(t *testing.T) {
		t.Parallel()
		waits := &inbox{pause: newPauseGate(heldKeys{"user": {"run-0": {}}})}
		s := newSearchSession(t, hookModelOf(finalScript("next")), withInbox(waits))
		done := goPrompt(context.Background(), s, "go")
		awaitPaused(t, s)
		s.Abort()
		if response := awaitRun(t, done); response.result.Status != RunStatusCanceled {
			t.Fatalf("the stopped Run = %q, want canceled", response.result.Status)
		}
		if waits.Paused() {
			t.Fatalf("a stopped Run left %v", waits.pause.keys)
		}
		completed(t, goPrompt(context.Background(), s, "next"))
	})
}

// The keys that wait for a Run are released as those of the Run before it, and go
// on waiting when no Run began.
func TestAPauseThatWaitsForItsRun(t *testing.T) {
	t.Parallel()
	model := hookModelOf(finalScript("done"))
	waits := &inbox{pause: newPauseGate(heldKeys{"a": {"run-0": {}}, "b": {"run-0": {}}})}
	s := newSearchSession(t, model, withInbox(waits))
	if _, err := s.Resume("run-1", "a"); !models.IsCode(err, models.CodeInvalidState) {
		t.Fatalf("Resume by a Run the key never held = %v, want invalid_state", err)
	}
	if state, err := s.Resume("run-0", "a"); err != nil || state.RunID != "" || len(state.Keys) != 0 {
		t.Fatalf("Resume before the Run begins = %+v, %v; want the zero state", state, err)
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Prompt(ended, models.UserMessage("go")); err == nil || model.calls() != 0 {
		t.Fatalf("Prompt with an ended ctx = %v after %d model calls", err, model.calls())
	}
	if _, held := waits.pause.keys["b"]["run-0"]; !held || len(waits.pause.keys) != 1 {
		t.Fatalf("a Session with no Run left %v, want b", waits.pause.keys)
	}
	mustResume(t, s, "run-0", "b")
	completed(t, goPrompt(context.Background(), s, "go"))
}
