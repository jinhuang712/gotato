package wireplay

import (
	"bytes"
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
)

// A stream cut after some output goes through the same retry as one cut before
// any: the same request is sent again, a model_retried Event says so, and the
// new reply is the whole reply. What was received before the cut stays in the
// Record as a log, and no model is sent it.

func TestACutReplyIsSentForAgainAndTheRunCompletes(t *testing.T) {
	for _, w := range fakeWires {
		for _, tc := range []struct {
			name, prompt, want string
			toolRuns           int
		}{
			{"after text", "a question [quirk:cut-after-text]", "fake: a question", 0},
			{"in tool arguments", "use-tool [quirk:cut-in-args]", "tool said: from-tool", 1},
		} {
			t.Run(w.name+"/"+tc.name, func(t *testing.T) {
				fake, client := newFake(t, w)
				session, recorder := newSession(t, client)
				result, err := session.Prompt(context.Background(), models.UserMessage(tc.prompt))
				if err != nil || result.Status != core.RunStatusCompleted || models.TextOf(*result.FinalMessage) != tc.want {
					t.Fatalf("result = %+v, err = %v", result, err)
				}
				if got := len(recorder.OfKind(core.EventKindModelRetried)); got != 1 {
					t.Fatalf("model_retried Events = %d: %v", got, recorder.Kinds())
				}
				if got := len(recorder.OfKind(core.EventKindToolStarted)); got != tc.toolRuns {
					t.Fatalf("the tool ran %d times, want %d: %v", got, tc.toolRuns, recorder.Kinds())
				}
				requests := fake.Requests()
				if len(requests) != 2+tc.toolRuns || requests[0].Outcome != "cut" || !bytes.Equal(requests[0].Body, requests[1].Body) {
					t.Fatalf("the cut request was not sent again unchanged: %+v", requests)
				}
				// The fake refuses a call that no result answers, so the request
				// after the tool holds the whole call and not the cut one.
				if last := requests[len(requests)-1]; last.Outcome != "ok" {
					t.Fatalf("the last request: %+v", last)
				}
			})
		}
	}
}

func TestTheTextBeforeACutIsALogThatNoModelIsSent(t *testing.T) {
	for _, w := range fakeWires {
		t.Run(w.name, func(t *testing.T) {
			fake, client := newFake(t, w)
			session, recorder := newSession(t, client)
			ctx := context.Background()
			if _, err := session.Prompt(ctx, models.UserMessage("a question [quirk:cut-after-text]")); err != nil {
				t.Fatal(err)
			}
			cut := recorder.OfKind(core.EventKindReplyCutOff)
			if len(cut) != 1 || models.TextOf(cut[0].(core.ReplyCutOff).Message) != "fake:" {
				t.Fatalf("the cut-off reply is not kept as a log: %v", recorder.Kinds())
			}
			// The order a reader sees: the retry first, so it drops what it had.
			want := []core.EventKind{core.EventKindReplyStarted, core.EventKindModelRetried, core.EventKindReplyCutOff, core.EventKindReplyStarted, core.EventKindReplyEnded}
			order := slices.DeleteFunc(recorder.Kinds(), func(kind core.EventKind) bool { return !slices.Contains(want, kind) })
			if !slices.Equal(order, want) {
				t.Fatalf("events = %v, want %v", order, want)
			}
			if _, err := session.Prompt(ctx, models.UserMessage("more")); err != nil {
				t.Fatal(err)
			}
			next := string(fake.Requests()[2].Body)
			if strings.Count(next, "fake:") != 1 || !strings.Contains(next, "fake: a question") {
				t.Fatalf("the next request holds the cut reply, or lost the whole one: %s", next)
			}
			cutOffs := 0
			for _, message := range session.Transcript().Messages() {
				if message.StopReason == models.StopReasonCutOff {
					cutOffs++
				}
			}
			if cutOffs != 1 {
				t.Fatalf("cut-off replies in the Transcript = %d, want 1", cutOffs)
			}
		})
	}
}

func TestCutsBeyondTheLimitFailTheRunWithModelFailure(t *testing.T) {
	session, recorder, calls := answeredBy(t, cutAfter(`{"content":"partial"}`))
	result, err := session.Prompt(context.Background(), models.UserMessage("hi"))
	if err == nil || result.Status != core.RunStatusFailed || result.Error == nil || result.Error.Code != models.CodeModelFailure {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	if got := len(recorder.OfKind(core.EventKindModelRetried)); got != retries || calls.Load() != 1+retries {
		t.Fatalf("model_retried Events = %d after %d requests, want %d retries", got, calls.Load(), retries)
	}
	// The cut-off replies before the last were retried; the last fails the Run.
	if got := len(recorder.OfKind(core.EventKindReplyCutOff)); got != 1+retries {
		t.Fatalf("reply_cut_off Events = %d, want %d: %v", got, 1+retries, recorder.Kinds())
	}
}

// A stream that ends because the person stopped it is no cut: an Abort sends
// nothing more, and an Interrupt only the request of its own Message.
func TestAStreamStoppedOnPurposeIsNotRetriedAsACut(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stop   func(*core.Session)
		status core.RunStatus
		calls  int32
	}{
		{"Abort", func(s *core.Session) { s.Abort() }, core.RunStatusCanceled, 1},
		{"Interrupt", func(s *core.Session) { _ = s.Interrupt(context.Background(), models.UserMessage("stop that")) }, core.RunStatusCompleted, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			begun := make(chan struct{})
			session, recorder, calls := answeredBy(t, func(w http.ResponseWriter, r *http.Request) {
				begin(w, `{"content":"partial"}`)
				close(begun)
				<-r.Context().Done()
			}, saying("after the interrupt"))
			go func() {
				<-begun
				tc.stop(session)
			}()
			result, _ := session.Prompt(context.Background(), models.UserMessage("hi"))
			if result.Status != tc.status || (result.Error == nil) != (tc.status == core.RunStatusCompleted) {
				t.Fatalf("result = %+v, want %s", result, tc.status)
			}
			if calls.Load() != tc.calls || len(recorder.OfKind(core.EventKindModelRetried)) != 0 {
				t.Fatalf("a stopped stream was retried: %d requests, %v", calls.Load(), recorder.Kinds())
			}
		})
	}
}

// A reasoning block that was cut is void too: the reply that follows is the
// whole reply.
func TestCutAfterReasoningIsRetried(t *testing.T) {
	session, recorder, _ := answeredBy(t, cutAfter(`{"reasoning_content":"thinking"}`), saying("answer"))
	result, err := session.Prompt(context.Background(), models.UserMessage("hi"))
	if err != nil || result.Status != core.RunStatusCompleted || models.TextOf(*result.FinalMessage) != "answer" {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	if len(recorder.OfKind(core.EventKindModelRetried)) != 1 || strings.Contains(models.ReasoningOf(*result.FinalMessage), "thinking") {
		t.Fatalf("events %v, final %+v", recorder.Kinds(), result.FinalMessage)
	}
}

// A Recap is written outside a Session, and its writer drops what a cut stream
// had delivered as a Session does: the request is sent again, and the Recap is
// the second reply alone.
func TestARecapOverACutStreamIsAskedForAgain(t *testing.T) {
	const whole = "## What happened\n- the whole of it"
	client, calls := clientAnsweredBy(t, cutAfter(`{"content":"## What happened"}`), saying(`## What happened\n- the whole of it`))
	segment := core.Segment{Number: 1, Messages: []models.Message{models.UserMessage("a question")}}
	message, err := compaction.ModelRecap{Model: client}.WriteMergeRecap(context.Background(), compaction.MergeRequest{Segments: []core.Segment{segment, segment}})
	if err != nil || models.TextOf(message) != whole || calls.Load() != 2 {
		t.Fatalf("text = %q, err = %v after %d requests, want %q after 2", models.TextOf(message), err, calls.Load(), whole)
	}
}
