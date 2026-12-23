package core

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// hookModel plays one script per call, and calls onCall with the index of the
// call first, while the call is in flight. A call past the scripts fails.
type hookModel struct {
	recordingModel

	onCall func(ctx context.Context, call int) error
}

func (m *hookModel) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	stream, err := m.recordingModel.Stream(ctx, request)
	if err != nil {
		return nil, err
	}
	if m.onCall != nil {
		if err := m.onCall(ctx, m.calls()-1); err != nil {
			return nil, err
		}
	}
	return stream, nil
}

// countedTool is a hookTool that counts its runs, and then calls hook, if any.
func countedTool(id string, runs *atomic.Int32, hook func()) hookTool {
	return hookTool{id: id, hook: func() {
		runs.Add(1)
		if hook != nil {
			hook()
		}
	}}
}

func hookModelOf(scripts ...[]models.ModelEvent) *hookModel {
	return &hookModel{scripts: scripts}
}

// goPrompt runs a Prompt on a goroutine of its own.
func goPrompt(ctx context.Context, s *Session, text string) <-chan promptResponse {
	done := make(chan promptResponse, 1)
	go func() {
		result, err := s.Prompt(ctx, models.UserMessage(text))
		done <- promptResponse{result: result, err: err}
	}()
	return done
}

func awaitRun(t *testing.T, done <-chan promptResponse) promptResponse {
	t.Helper()
	select {
	case response := <-done:
		return response
	case <-time.After(5 * time.Second):
		t.Fatal("the Run did not settle")
		return promptResponse{}
	}
}

func completed(t *testing.T, done <-chan promptResponse) RunResult {
	t.Helper()
	response := awaitRun(t, done)
	if response.err != nil || response.result.Status != RunStatusCompleted {
		t.Fatalf("the Run settled as %q, %v; want completed", response.result.Status, response.err)
	}
	return response.result
}

// awaitPaused waits until the Run has stopped at a safe point.
func awaitPaused(t *testing.T, s *Session) PauseState {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if state := s.PauseState(); state.Waiting {
			return state
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("the paused Run never stopped: %+v", s.PauseState())
	return PauseState{}
}

func mustPause(t *testing.T, s *Session, key string) PauseState {
	t.Helper()
	state, err := s.Pause("", key)
	if err != nil {
		t.Errorf("Pause(%q) = %v", key, err)
	}
	return state
}

func mustResume(t *testing.T, s *Session, run models.RunID, key string) PauseState {
	t.Helper()
	state, err := s.Resume(run, key)
	if err != nil {
		t.Errorf("Resume(%q) = %v", key, err)
	}
	return state
}

func countKind(kinds []EventKind, kind EventKind) int {
	n := 0
	for _, k := range kinds {
		if k == kind {
			n++
		}
	}
	return n
}

// A Run paused during each of its model calls and Tools stops at each safe
// point, and is the same Run with the same Events and the same Transcript as
// one that was never paused.
func TestAPausedRunIsTheSameRunOnceResumed(t *testing.T) {
	t.Parallel()
	run := func(pause bool) (kinds []EventKind, transcript []string, stops int, result RunResult) {
		var s *Session
		var runs atomic.Int32
		hold := func() {
			if pause {
				mustPause(t, s, "test")
			}
		}
		model := hookModelOf(callsScript("first", "second"), finalScript("done"))
		model.onCall = func(context.Context, int) error { hold(); return nil }
		s = newSearchSession(t, model, WithTools(countedTool("first", &runs, hold), countedTool("second", &runs, hold)))
		seen := recordAll(t, s)
		done := goPrompt(context.Background(), s, "go")
		if pause {
			// Before the Pre chain of the calls, between the two groups, and
			// between the two Turns. The final reply ends the paused Run.
			for want := range 3 {
				state := awaitPaused(t, s)
				if model.calls() != 1 || int(runs.Load()) != want {
					t.Fatalf("stop %d: %d model calls and %d Tool runs, want 1 and %d", want, model.calls(), runs.Load(), want)
				}
				if state = mustResume(t, s, state.RunID, "test"); state.Waiting || len(state.Keys) != 0 {
					t.Fatalf("state after the last key went = %+v", state)
				}
				stops++
			}
		}
		result = completed(t, done)
		for _, message := range s.Transcript().Messages() {
			transcript = append(transcript, string(message.Role)+":"+models.TextOf(message))
			if message.RunID != result.RunID {
				t.Errorf("%s belongs to %q, want %q", message.Role, message.RunID, result.RunID)
			}
		}
		return seen.kinds(), transcript, stops, result
	}
	wantKinds, wantTranscript, _, plain := run(false)
	kinds, transcript, stops, paused := run(true)
	if stops != 3 || !slices.Equal(kinds, wantKinds) {
		t.Errorf("after %d stops the Events are\n%v, want\n%v", stops, kinds, wantKinds)
	}
	if !slices.Equal(transcript, wantTranscript) {
		t.Errorf("transcript = %v, want %v", transcript, wantTranscript)
	}
	if paused.Metrics.Turns != plain.Metrics.Turns {
		t.Errorf("turns = %d, want %d", paused.Metrics.Turns, plain.Metrics.Turns)
	}
}

// Pause answers at once while the model call it cannot stop is in flight, and
// the Tool that the reply then asks for does not run.
func TestPauseDuringAModelCallStopsBeforeItsTools(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{toolCallScript(), finalScript("done")}, started: make(chan int, 2), gate: make(chan struct{}, 2)}
	tool := &scriptedTool{}
	before := &countingPre{}
	s := newSearchSession(t, model, WithTools(tool), WithExtension(before))
	seen := recordAll(t, s)
	done := goPrompt(context.Background(), s, "go")
	waitForCall(t, model.started, 0)

	state := mustPause(t, s, "user")
	if state.RunID == "" || state.Waiting || !slices.Equal(state.Keys, []string{"user"}) {
		t.Fatalf("Pause during the model call = %+v, want requested and not waiting", state)
	}
	model.gate <- struct{}{}
	awaitPaused(t, s)
	if tool.count() != 0 || before.calls.Load() != 0 {
		t.Fatalf("a paused Run ran %d Tools and %d Pre hooks", tool.count(), before.calls.Load())
	}
	kinds := seen.kinds()
	if countKind(kinds, EventKindReplyEnded) != 1 || countKind(kinds, EventKindToolStarted) != 0 {
		t.Fatalf("Events of the waiting Run = %v", kinds)
	}

	mustResume(t, s, state.RunID, "user")
	model.gate <- struct{}{}
	if result := completed(t, done); result.RunID != state.RunID || tool.count() != 1 {
		t.Fatalf("Run %q ran the Tool %d times, want %q once", result.RunID, tool.count(), state.RunID)
	}
}

// What a Run did before it waits is stored before it waits, and a Steer or an
// Interrupt that arrives meanwhile resumes nothing and is read first.
func TestMessagesWaitWithAPausedRun(t *testing.T) {
	t.Parallel()
	var s *Session
	model := hookModelOf(callsScript("first"), finalScript("done"))
	journal := &journalTranscript{}
	tool := hookTool{id: "first", hook: func() { mustPause(t, s, "user") }}
	s = newSearchSession(t, model, WithTools(tool), WithTranscript(journal))
	done := goPrompt(context.Background(), s, "go")
	state := awaitPaused(t, s)
	if kinds := journal.kinds(); kinds[len(kinds)-1] != EventKindTurnEnded {
		t.Fatalf("the waiting Run stored %v, want its turn_ended last", kinds)
	}

	ctx := context.Background()
	if err := s.Steer(ctx, models.UserMessage("steer")); err != nil {
		t.Fatal(err)
	}
	if err := s.Interrupt(ctx, models.UserMessage("interrupt")); err != nil {
		t.Fatal(err)
	}
	if now := s.PauseState(); !now.Waiting || model.calls() != 1 {
		t.Fatalf("a message resumed the Run: %+v, %d model calls", now, model.calls())
	}
	mustResume(t, s, state.RunID, "user")
	completed(t, done)
	var got []string
	for _, message := range model.transcript(1) {
		got = append(got, string(message.Role)+":"+models.TextOf(message))
	}
	want := []string{"user:go", "assistant:", "tool_result:ok", "user:steer", "user:interrupt"}
	if !slices.Equal(got, want) {
		t.Fatalf("the model call after the pause read %v, want %v", got, want)
	}
}

// A pause that arrives once the request is built, while a TurnPreparer works,
// still stops the model call, which then reads what came meanwhile.
func TestAPauseDuringThePreparationStopsTheModelCall(t *testing.T) {
	t.Parallel()
	model := hookModelOf(finalScript("done"))
	preparer := &hookPreparer{}
	s := newSearchSession(t, model, WithExtension(preparer))
	preparer.onPrepare = func(PendingTurn) bool { mustPause(t, s, "user"); return false }
	done := goPrompt(context.Background(), s, "go")
	state := awaitPaused(t, s)
	if err := s.Steer(context.Background(), models.UserMessage("steer")); err != nil {
		t.Fatal(err)
	}
	if model.calls() != 0 {
		t.Fatal("a paused Run called the Model")
	}
	mustResume(t, s, state.RunID, "user")
	if result := completed(t, done); result.Metrics.Turns != 1 || !containsUserText(model.transcript(0), "steer") {
		t.Fatalf("after %d Turns the model read %v, want the steer in Turn 1", result.Metrics.Turns, model.transcript(0))
	}
}
