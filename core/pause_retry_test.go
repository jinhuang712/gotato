package core

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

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
			if kinds := seen.kinds(); model.calls() != 1 || runs.Load() != 0 || !slices.Equal(attempts, []int{1, 2}) ||
				countKind(kinds, EventKindContextBuilt) != 1 || countKind(kinds, EventKindReplyEnded) != 1 {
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
	waits := &inbox{}
	s = newSearchSession(t, model, withInbox(waits))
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
	if left := waits.Empty(); len(left) != 1 || models.TextOf(left[0].Message) != "steer" {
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
