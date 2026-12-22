package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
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
	tool := &countingTool{}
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

// A request refused as too long is not shortened and sent again while the Run
// is paused.
func TestAPausedRunDoesNotRetryARefusedRequest(t *testing.T) {
	t.Parallel()
	model := hookModelOf(finalScript("unused"), finalScript("done"))
	preparer := &hookPreparer{}
	s := newSearchSession(t, model, WithExtension(preparer))
	var overflows int
	preparer.onPrepare = func(pending PendingTurn) bool {
		if pending.Overflow {
			overflows++
		}
		return pending.Overflow
	}
	model.onCall = func(_ context.Context, call int) error {
		if call > 0 {
			return nil
		}
		mustPause(t, s, "user")
		return overflowError{overflow: true}
	}
	done := goPrompt(context.Background(), s, "go")
	state := awaitPaused(t, s)
	if model.calls() != 1 || overflows != 0 {
		t.Fatalf("a paused Run made %d model calls and %d preparations of the retry", model.calls(), overflows)
	}
	mustResume(t, s, state.RunID, "user")
	completed(t, done)
	if model.calls() != 2 || overflows != 1 {
		t.Fatalf("the resumed Run made %d model calls and %d preparations of the retry, want 2 and 1", model.calls(), overflows)
	}
}

// retryingModel fails its first call twice and sends the request again itself,
// within that call and its own budget, as the wire client does. With partial,
// it does so after some output, from Recv.
type retryingModel struct {
	hookModel
	partial bool
	// onRetry is called after each retry is announced, in its backoff.
	onRetry func()
}

func (m *retryingModel) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	stream, err := m.hookModel.Stream(ctx, request)
	if err != nil || m.calls() > 1 {
		return stream, err
	}
	if m.partial {
		return &retryingStream{model: m, stream: stream}, nil
	}
	return stream, m.retry(ctx)
}

func (m *retryingModel) retry(ctx context.Context) error {
	for attempt := range 2 {
		models.ReportModelRetry(ctx, models.ModelRetry{Attempt: attempt + 1, Error: "overloaded"})
		m.onRetry()
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return nil
}

type retryingStream struct {
	model  *retryingModel
	stream models.ModelStream
	reads  int
}

func (s *retryingStream) Recv(ctx context.Context) (models.ModelEvent, error) {
	s.reads++
	switch s.reads {
	case 1:
		return models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: "half"}, nil
	case 2:
		if err := s.model.retry(ctx); err != nil {
			return models.ModelEvent{}, err
		}
	}
	return s.stream.Recv(ctx)
}

func (s *retryingStream) Close() error { return s.stream.Close() }

// The retries and the backoff of a Model are inside its one call: a pause
// neither cuts them nor makes the call anew, which would reset the Model's
// budget and skip its backoff. The Run stops after the call, before its Tool.
func TestAPauseLeavesTheRetriesOfAModelCallAlone(t *testing.T) {
	t.Parallel()
	for _, partial := range []bool{false, true} {
		t.Run(fmt.Sprintf("partial=%t", partial), func(t *testing.T) {
			t.Parallel()
			var s *Session
			var runs atomic.Int32
			model := &retryingModel{scripts: [][]models.ModelEvent{callsScript("first"), finalScript("done")}, partial: partial}
			model.onRetry = func() {
				if state := mustPause(t, s, "user"); state.Waiting {
					t.Errorf("state in the Model's backoff = %+v, want still in flight", state)
				}
			}
			s = newSearchSession(t, model, WithTools(countedTool("first", &runs, nil)))
			seen := recordAll(t, s)
			done := goPrompt(context.Background(), s, "go")
			state := awaitPaused(t, s)
			var attempts []int
			for _, event := range seen.events() {
				if retried, ok := event.(ModelRetried); ok {
					attempts = append(attempts, retried.Attempt)
				}
			}
			if kinds := seen.kinds(); model.calls() != 1 || runs.Load() != 0 || !slices.Equal(attempts, []int{1, 2}) || countKind(kinds, EventKindContextBuilt) != 1 || countKind(kinds, EventKindReplyEnded) != 1 {
				t.Fatalf("the paused Run made %d calls with the retries %v and %d Tool runs: %v", model.calls(), attempts, runs.Load(), kinds)
			}
			mustResume(t, s, state.RunID, "user")
			completed(t, done)
			if model.calls() != 2 || runs.Load() != 1 {
				t.Fatalf("the resumed Run made %d calls and %d Tool runs, want 2 and 1", model.calls(), runs.Load())
			}
		})
	}
}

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
	tool := &countingTool{}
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
				key := fmt.Sprint(i)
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

// overflowsOnce makes the first call of model fail as too long, after during,
// and leaves the others to their scripts.
func overflowsOnce(model *hookModel, during func()) {
	model.onCall = func(_ context.Context, call int) error {
		if call > 0 {
			return nil
		}
		during()
		return overflowError{overflow: true}
	}
}

// A refused request that nothing shortens is not sent again, so a Steer that
// came while the Run waited is not taken by a Run that ends without reading it.
func TestASteerIsNotTakenByARunThatDoesNotRetry(t *testing.T) {
	t.Parallel()
	var s *Session
	model := hookModelOf(finalScript("unused"))
	overflowsOnce(model, func() { mustPause(t, s, "user") })
	s = newSearchSession(t, model, withQueueHandoff())
	seen := recordAll(t, s)
	done := goPrompt(context.Background(), s, "go")
	state := awaitPaused(t, s)
	if err := s.Steer(context.Background(), models.UserMessage("steer")); err != nil {
		t.Fatal(err)
	}
	mustResume(t, s, state.RunID, "user")
	if response := awaitRun(t, done); !models.IsCode(response.err, models.CodeContextOverflow) || model.calls() != 1 {
		t.Fatalf("the Run ended with %v after %d model calls, want the refusal after 1", response.err, model.calls())
	}
	if left := s.takeQueued(); len(left) != 1 || models.TextOf(left[0].Message) != "steer" {
		t.Fatalf("the Run left %+v, want the steer", left)
	}
	if containsUserText(s.Transcript().Messages(), "steer") || countKind(seen.kinds(), EventKindModelRetried) != 0 {
		t.Fatalf("the Run took the steer or recorded a retry: %v", seen.kinds())
	}
}

// A Run paused while its refused request is shortened records the retry as it
// makes it: none when it is stopped first. The retry reads what came meanwhile.
func TestARetryIsRecordedOnceItIsMade(t *testing.T) {
	t.Parallel()
	for _, during := range []string{"call", "preparation"} {
		for _, resume := range []bool{true, false} {
			t.Run(fmt.Sprintf("paused in the %s, resume=%t", during, resume), func(t *testing.T) {
				t.Parallel()
				var s *Session
				pauseIn := func(step string) {
					if step == during {
						mustPause(t, s, "user")
					}
				}
				model := hookModelOf(finalScript("unused"), finalScript("done"))
				overflowsOnce(model, func() { pauseIn("call") })
				s = newSearchSession(t, model, WithExtension(&hookPreparer{onPrepare: func(pending PendingTurn) bool {
					if pending.Overflow {
						pauseIn("preparation")
					}
					return pending.Overflow
				}}))
				seen := recordAll(t, s)
				done := goPrompt(context.Background(), s, "go")
				state := awaitPaused(t, s)
				if err := s.Steer(context.Background(), models.UserMessage("steer")); err != nil {
					t.Fatal(err)
				}
				if countKind(seen.kinds(), EventKindModelRetried) != 0 {
					t.Fatal("the waiting Run recorded a retry it has not made")
				}
				if !resume {
					s.Abort()
					if response := awaitRun(t, done); response.result.Status != RunStatusCanceled || model.calls() != 1 || countKind(seen.kinds(), EventKindModelRetried) != 0 {
						t.Fatalf("the stopped Run = %q after %d calls: %v", response.result.Status, model.calls(), seen.kinds())
					}
					return
				}
				mustResume(t, s, state.RunID, "user")
				completed(t, done)
				if model.calls() != 2 || !containsUserText(model.transcript(1), "steer") || countKind(seen.kinds(), EventKindModelRetried) != 1 {
					t.Fatalf("after %d calls the retry read %v: %v", model.calls(), model.transcript(1), seen.kinds())
				}
			})
		}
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
				if err := s.awaitResume(tc.ctx); err != nil {
					t.Fatalf("a resumed Run = %v, want it to go on", err)
				}
				if err := s.Close(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.awaitResume(tc.ctx); err == nil || err.Code != tc.want {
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
	s.run.pause.hold("user")
	for ctx, want := range map[context.Context]models.ErrorCode{expired: models.CodeDeadlineExceeded, context.Background(): models.CodeCanceled} {
		if err := s.awaitResume(ctx); err == nil || err.Code != want {
			t.Errorf("awaitResume = %v, want %s", err, want)
		}
		if s.run.pause.waiting {
			t.Error("a Run that is to end still says it waits")
		}
	}
}

// A Run that is paused again while its refused request is shortened, and then
// stopped, takes nothing: the Steer that came is not committed.
func TestARunStoppedBeforeItsRetryTakesNoSteer(t *testing.T) {
	t.Parallel()
	var s *Session
	model := hookModelOf(finalScript("unused"), finalScript("unused"))
	overflowsOnce(model, func() { mustPause(t, s, "call") })
	s = newSearchSession(t, model, WithExtension(&hookPreparer{onPrepare: func(pending PendingTurn) bool {
		if pending.Overflow {
			mustPause(t, s, "preparation")
		}
		return pending.Overflow
	}}))
	seen := recordAll(t, s)
	done := goPrompt(context.Background(), s, "go")
	run := awaitPaused(t, s).RunID
	if err := s.Steer(context.Background(), models.UserMessage("steer")); err != nil {
		t.Fatal(err)
	}
	mustResume(t, s, run, "call")
	for state := awaitPaused(t, s); !slices.Equal(state.Keys, []string{"preparation"}); state = awaitPaused(t, s) {
		time.Sleep(time.Millisecond)
	}
	s.Abort()
	if response := awaitRun(t, done); response.result.Status != RunStatusCanceled || model.calls() != 1 {
		t.Fatalf("the stopped Run = %q after %d calls, want canceled after 1", response.result.Status, model.calls())
	}
	if containsUserText(s.Transcript().Messages(), "steer") || countKind(seen.kinds(), EventKindModelRetried) != 0 {
		t.Fatalf("the stopped Run took the steer or recorded a retry: %v", seen.kinds())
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
	s, first := failsPaused(t, []string{"a", "b", "c"}, withQueueHandoff())
	// Between two Runs a key is released by the ID of the Run that is over.
	if state, err := s.Resume(first, "c"); err != nil || state.RunID != "" || len(state.Keys) != 0 {
		t.Fatalf("Resume between two Runs = %+v, %v; want the zero state", state, err)
	}
	if _, err := s.Resume(first, "c"); !models.IsCode(err, models.CodeInvalidState) {
		t.Fatalf("a second Resume between two Runs = %v, want invalid_state", err)
	}

	// The second Run fails before it waits.
	var second models.RunID
	left := s.takePause()
	s = newSearchSession(t, hookModelOf(), withQueueHandoff(), withRunStart(func(run models.RunID) {
		second = run
		panic("no start")
	}))
	s.seedPause(left)
	if response := awaitRun(t, goPrompt(context.Background(), s, "second")); response.result.Status != RunStatusFailed {
		t.Fatalf("the second Run = %q, want failed", response.result.Status)
	}

	model := hookModelOf(finalScript("done"), finalScript("next"))
	left = s.takePause()
	s = newSearchSession(t, model, withQueueHandoff())
	s.seedPause(left)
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
// go when there is none to start, and hold no other Run of the Session.
func TestAPauseIsNotLeftToAnotherRun(t *testing.T) {
	t.Parallel()
	keys := []string{"user"}
	t.Run("no handoff", func(t *testing.T) {
		t.Parallel()
		s, _ := failsPaused(t, keys)
		if left := s.takePause(); len(left) != 0 {
			t.Fatalf("a Run that keeps no queue left %v", left)
		}
	})
	t.Run("next run", func(t *testing.T) {
		t.Parallel()
		s, _ := failsPaused(t, keys, withQueueHandoff())
		completed(t, goPrompt(context.Background(), s, "next"))
		if left := s.takePause(); len(left) != 0 {
			t.Fatalf("the next Run left %v", left)
		}
	})
	t.Run("closed", func(t *testing.T) {
		t.Parallel()
		s, _ := failsPaused(t, keys, withQueueHandoff())
		if err := s.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
		if left := s.takePause(); len(left) != 0 {
			t.Fatalf("a closed Session left %v", left)
		}
	})
	t.Run("stopped", func(t *testing.T) {
		t.Parallel()
		s := newSearchSession(t, hookModelOf(finalScript("next")), withQueueHandoff())
		s.seedPause(heldKeys{"user": {"run-0": {}}})
		done := goPrompt(context.Background(), s, "go")
		awaitPaused(t, s)
		s.Abort()
		if response := awaitRun(t, done); response.result.Status != RunStatusCanceled {
			t.Fatalf("the stopped Run = %q, want canceled", response.result.Status)
		}
		if left := s.takePause(); len(left) != 0 {
			t.Fatalf("a stopped Run left %v", left)
		}
		completed(t, goPrompt(context.Background(), s, "next"))
	})
}

// The keys given to a Session before its Run begins are released as those of the
// Run before it, and go on to the next Session when no Run began.
func TestAPauseThatWaitsForItsRun(t *testing.T) {
	t.Parallel()
	model := hookModelOf(finalScript("done"))
	s := newSearchSession(t, model, withQueueHandoff())
	s.seedPause(heldKeys{"a": {"run-0": {}}, "b": {"run-0": {}}})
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
	left := s.takePause()
	if !heldOn(left, "b", "run-0") || len(left) != 1 {
		t.Fatalf("a Session with no Run left %v, want b", left)
	}
	s.seedPause(left)
	mustResume(t, s, "run-0", "b")
	completed(t, goPrompt(context.Background(), s, "go"))
}
