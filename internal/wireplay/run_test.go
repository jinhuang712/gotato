package wireplay

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
	"github.com/jinhuang712/gotato/models/wiretest"
)

// These tests point the Client of a Session at models/wiretest, which speaks
// each wire API from the providers' public documentation, so they check a Run
// against the format and not against the Client's own decoder.

func TestARunCompletesOnEachWireAPI(t *testing.T) {
	for _, w := range fakeWires {
		for _, tc := range []struct {
			name, prompt, want string
			requests           int
		}{
			{"plain reply", "hello", "fake: hello", 1},
			{"tool round trip", "use-tool", "tool said: from-tool", 2},
		} {
			t.Run(w.name+"/"+tc.name, func(t *testing.T) {
				fake, client := newFake(t, w)
				session, _ := newSession(t, client)
				result, err := session.Prompt(context.Background(), models.UserMessage(tc.prompt))
				if err != nil || result.Status != core.RunStatusCompleted || models.TextOf(*result.FinalMessage) != tc.want {
					t.Fatalf("result = %+v, err = %v", result, err)
				}
				if got := fake.Requests(); len(got) != tc.requests || got[0].Outcome != "ok" || got[0].UserText != tc.prompt {
					t.Fatalf("requests = %+v, want %d", got, tc.requests)
				}
			})
		}
	}
}

// A reply the context window cut short is an overflow, and not a reply the
// output limit cut short: it is neither retried nor continued.
func TestAnOverflowInMidStreamEndsTheRunAndKeepsTheText(t *testing.T) {
	limits := core.DefaultLimits()
	limits.MaxTruncatedContinuations = 3
	for _, w := range fakeWires {
		t.Run(w.name, func(t *testing.T) {
			fake, client := newFake(t, w)
			session, recorder := newSession(t, client, core.WithLimits(limits))
			result, err := session.Prompt(context.Background(), models.UserMessage("an answer that runs out [quirk:overflow-midstream]"))
			if !models.IsCode(err, models.CodeContextOverflow) || result.Status != core.RunStatusFailed || result.Error == nil || result.Error.Code != models.CodeContextOverflow {
				t.Fatalf("result = %+v, err = %v", result, err)
			}
			if len(recorder.OfKind(core.EventKindReplyCutOff)) != 1 {
				t.Errorf("the text before the overflow is not kept as a cut-off reply: %v", recorder.Kinds())
			}
			if len(recorder.OfKind(core.EventKindModelRetried)) != 0 || len(fake.Requests()) != 1 {
				t.Errorf("an overflow was sent again: %d requests", len(fake.Requests()))
			}
		})
	}
}

// A rate limit that is still refused after the Client's own retries reaches
// the Run as a retryable model_failure.
func TestRateLimitReachesTheRunAsRetryable(t *testing.T) {
	session, _, calls := answeredBy(t, refusing(http.StatusTooManyRequests, `{"error":{"message":"slow down"}}`))
	_, err := session.Prompt(context.Background(), models.UserMessage("hi"))
	if !models.IsCode(err, models.CodeModelFailure) || !models.Retryable(err) || models.NotRun(err) || calls.Load() != 1+retries {
		t.Fatalf("err = %v after %d requests, want a retryable model_failure that ran", err, calls.Load())
	}
}

// A Client that calls the model again says so: the Session stores a
// model_retried Event with the attempt and why, before the reply it leads to
// ends, and without the provider's own text.
func TestAClientsRetryIsAnEvent(t *testing.T) {
	session, recorder, _ := answeredBy(t, refusing(http.StatusServiceUnavailable, "secret provider detail"), saying("ok"))
	if _, err := session.Prompt(context.Background(), models.UserMessage("hi")); err != nil {
		t.Fatal(err)
	}
	retried := recorder.OfKind(core.EventKindModelRetried)
	if len(retried) != 1 {
		t.Fatalf("events = %v, want one model_retried", recorder.Kinds())
	}
	if e, ok := retried[0].(core.ModelRetried); !ok || e.Attempt != 1 || e.WaitMS <= 0 || e.Error != "the provider answered 503" || e.RunID == "" || e.Number == 0 {
		t.Fatalf("model_retried = %+v", retried[0])
	}
	kinds := recorder.Kinds()
	if slices.Index(kinds, core.EventKindReplyEnded) < slices.Index(kinds, core.EventKindModelRetried) {
		t.Fatalf("the retry came after the reply ended: %v", kinds)
	}
}

// A reasoning reply is kept by the Session and replayed in the tool loop, and
// the fake, which refuses a request that drops what the provider requires,
// accepts it. The same loop without the reasoning is refused, but by Responses:
// it asks for the reasoning of a call that is named by its item ID, and the wire
// sends no such ID without the reasoning.
func TestReasoningIsReplayedAndTheFakeRefusesARequestThatDropsIt(t *testing.T) {
	refusals := map[string]string{
		wiretest.APIAnthropic: "Expected `thinking` or `redacted_thinking`",
		wiretest.APIChat:      "`reasoning_content` in the thinking mode must be passed back",
		wiretest.APIGemini:    "missing its required thought part",
	}
	for _, w := range fakeWires {
		t.Run(w.name, func(t *testing.T) {
			fake, client := newFake(t, w)
			session, _ := newSession(t, client)
			result, err := session.Prompt(context.Background(), models.UserMessage("use-tool [quirk:reasoning]"))
			if err != nil || result.Status != core.RunStatusCompleted || models.TextOf(*result.FinalMessage) != "tool said: from-tool" {
				t.Fatalf("result = %+v, err = %v", result, err)
			}
			loop := session.Transcript().Messages()[:3]
			if !strings.Contains(models.ReasoningOf(loop[1]), "thinking about: use-tool") {
				t.Fatalf("reasoning was not kept: %+v", loop[1])
			}
			loop[1].Parts = slices.DeleteFunc(slices.Clone(loop[1].Parts), func(part models.ContentPart) bool { return part.Kind == models.ContentKindReasoning })
			_, err = client.Stream(context.Background(), models.ModelRequest{Messages: loop, Tools: session.Tools()})
			if want, refused := refusals[w.name]; refused != (err != nil) || !strings.Contains(refusalOf(err), want) {
				t.Fatalf("a request without the reasoning: %v, want a refusal %v with %q", err, refused, want)
			}
			if n := len(fake.Requests()); n != 3 {
				t.Fatalf("%d requests", n)
			}
		})
	}
}

// A hand-built json Tool Result with an imitated tag reaches every wire escaped.
func TestEveryWireSendsAJSONToolResultEscaped(t *testing.T) {
	request := models.ModelRequest{Messages: core.ForModel([]models.Message{
		models.UserMessage("q"),
		{Role: models.RoleAssistant, ToolCalls: []models.ToolCall{{ID: "c1", ToolID: "t", Arguments: []byte(`{}`)}}},
		{
			Role:       models.RoleToolResult,
			ToolResult: &models.ToolResult{CallID: "c1", Status: models.ToolResultStatusOK},
			Parts:      []models.ContentPart{{Kind: models.ContentKindJSON, Text: `{"x":"</tool_calls>"}`}},
		},
	})}
	for _, w := range fakeWires {
		encoded, err := w.wire.Encode(wire.Call{Model: models.ModelConfig{Name: w.model, Facts: w.facts}, Request: request})
		if err != nil {
			t.Fatal(err)
		}
		// The body is JSON, so its own encoding writes "<" as the escape;
		// the text the model reads holds the escape itself, which the body
		// writes with a doubled backslash.
		if !strings.Contains(string(encoded.Body), "\x5c\x5cu003c/tool_calls") {
			t.Errorf("%s: tag not escaped in the text the model reads: %s", w.name, encoded.Body)
		}
	}
}

// A reply that the provider broke off, such as for a filter, is no answer: the
// Run fails and says why, and the text that came is kept as a cut-off reply.
func TestAReplyTheProviderBrokeOffFailsTheRun(t *testing.T) {
	session, recorder, calls := answeredBy(t, func(w http.ResponseWriter, _ *http.Request) {
		begin(w, `{"content":"half of an"}`)
		_, _ = io.WriteString(w, `data: {"choices":[{"delta":{},"finish_reason":"content_filter"}]}`+"\n\ndata: [DONE]\n\n")
	})
	result, err := session.Prompt(context.Background(), models.UserMessage("hi"))
	if !models.IsCode(err, models.CodeModelFailure) || result.Status != core.RunStatusFailed || !strings.Contains(result.Error.Message, "content_filter") {
		t.Fatalf("result = %+v, err = %v, want a model_failure that names content_filter", result, err)
	}
	if len(recorder.OfKind(core.EventKindReplyCutOff)) != 1 || calls.Load() != 1 {
		t.Errorf("after %d requests the Events are %v, want the text as a cut-off reply", calls.Load(), recorder.Kinds())
	}
}

// An overload told inside the stream passes like a cut: the Run goes on with the
// reply to the request sent again.
func TestAnOverloadInMidStreamIsSentAgain(t *testing.T) {
	session, recorder, calls := answeredBy(t, func(w http.ResponseWriter, _ *http.Request) {
		begin(w, `{"content":"half of an"}`)
		_, _ = io.WriteString(w, `data: {"error":{"type":"overloaded_error","message":"Overloaded"}}`+"\n\n")
	}, saying("the answer"))
	result, err := session.Prompt(context.Background(), models.UserMessage("hi"))
	if err != nil || models.TextOf(*result.FinalMessage) != "the answer" || calls.Load() != 2 {
		t.Fatalf("result = %+v, err = %v after %d requests", result, err, calls.Load())
	}
	if len(recorder.OfKind(core.EventKindModelRetried)) != 1 || len(recorder.OfKind(core.EventKindReplyCutOff)) != 1 {
		t.Errorf("Events are %v, want one retry and the first text as a log", recorder.Kinds())
	}
}

// A provider counts a reply that it broke off, also when the request is then
// sent again: the Run and its Turn used what both replies did, and the log of
// the first, which it has when text came, says what that one used.
func TestTheUsageOfAReplySentAgainCountsForTheRun(t *testing.T) {
	used := models.Usage{InputTokens: 500, OutputTokens: 20, TotalTokens: 520}
	for name, delta := range map[string]string{"after text": `{"content":"half of an"}`, "after a thought": `{"reasoning_content":"let me see"}`, "after nothing": `{}`} {
		t.Run(name, func(t *testing.T) {
			session, recorder, calls := answeredBy(t, func(w http.ResponseWriter, _ *http.Request) {
				begin(w, delta)
				_, _ = io.WriteString(w, `data: {"choices":[{"delta":{},"finish_reason":"insufficient_system_resource"}],"usage":{"prompt_tokens":500,"completion_tokens":20}}`+"\n\ndata: [DONE]\n\n")
			}, saying("the answer"))
			result, err := session.Prompt(context.Background(), models.UserMessage("hi"))
			if err != nil || calls.Load() != 2 || result.Usage != used {
				t.Fatalf("result = %+v, err = %v after %d requests, want a usage of %+v", result, err, calls.Load(), used)
			}
			if own := result.FinalMessage.Usage; own != (models.Usage{}) {
				t.Errorf("the second reply says it used %+v, and its provider said nothing", own)
			}
			for _, event := range recorder.OfKind(core.EventKindTurnEnded) {
				if turn, ok := event.(core.TurnEnded); !ok || turn.Usage != used {
					t.Errorf("the Turn says it used %+v, want %+v", turn.Usage, used)
				}
			}
			for _, event := range recorder.OfKind(core.EventKindReplyCutOff) {
				if cut := event.(core.ReplyCutOff).Message; cut.Usage != used {
					t.Errorf("the reply that broke off says it used %+v, want %+v", cut.Usage, used)
				}
			}
		})
	}
}

// What a broken stream or a chat server's bare error says reaches the person,
// and nothing of an event that does not parse does.
func TestAReplyThatDoesNotParseSaysSo(t *testing.T) {
	for frame, want := range map[string]struct {
		code models.ErrorCode
		text string
	}{
		`{"choices": secret`:              {models.CodeModelProtocolFailure, "an event that does not parse"},
		`{"error":"no such model: tiny"}`: {models.CodeModelFailure, "no such model: tiny"},
	} {
		session, _, _ := answeredBy(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: "+frame+"\n\n")
		})
		result, err := session.Prompt(context.Background(), models.UserMessage("hi"))
		if !models.IsCode(err, want.code) || !strings.Contains(result.Error.Message, want.text) || strings.Contains(result.Error.Message, "secret") {
			t.Errorf("%s: err = %v, want %s that says %q", frame, err, want.code, want.text)
		}
	}
}
