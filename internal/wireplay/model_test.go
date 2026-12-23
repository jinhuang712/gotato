package wireplay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
	"github.com/jinhuang712/gotato/models/wiretest"
)

// fallbackReply scripts, per wire API, a reply in which the provider reports
// another model than the one requested, as a gateway with fallbacks does.
var fallbackReply = map[API][]string{
	APIChatCompletions: {
		`{"model":"fallback-model","choices":[{"delta":{"content":"ok"}}]}`,
		`{"model":"fallback-model","choices":[{"delta":{},"finish_reason":"stop"}]}`,
		`[DONE]`,
	},
	APIResponses: {
		`{"type":"response.created","response":{"id":"r1","status":"in_progress","model":"fallback-model"}}`,
		`{"type":"response.output_text.delta","output_index":0,"delta":"ok"}`,
		`{"type":"response.output_item.done","output_index":0,"item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}}`,
		`{"type":"response.completed","response":{"id":"r1","status":"completed","model":"fallback-model"}}`,
	},
	APIAnthropicMessages: {
		`{"type":"message_start","message":{"model":"fallback-model","usage":{"input_tokens":5,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}`,
		`{"type":"message_stop"}`,
	},
	APIGemini: {
		`{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]}}],"modelVersion":"fallback-model"}`,
		`{"candidates":[{"content":{"role":"model","parts":[]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":1,"totalTokenCount":6}}`,
	},
}

// The model a provider reports is recorded on the reply, so a Session behind
// a gateway knows which model answered, and it is never sent back.
func TestReplyRecordsTheModelThatAnswered(t *testing.T) {
	for _, api := range wireAPIs {
		t.Run(string(api), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				writeReply(t, w, fallbackReply[api])
			}))
			defer server.Close()
			model := modelOf(models.ModelFacts{})
			model.Name = "requested-model"
			client := newClientFor(t, wireOf(api), server.URL, model, wire.WithRetry(wire.Retry{}))
			session, err := core.NewSession(context.Background(), core.WithModel(client))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = session.Close(context.Background()) }()
			result, err := session.Prompt(context.Background(), models.UserMessage("go"))
			if err != nil {
				t.Fatal(err)
			}
			if result.FinalMessage == nil || result.FinalMessage.Model != "fallback-model" {
				t.Fatalf("reply = %+v, want Model fallback-model", result.FinalMessage)
			}
		})
	}
}

// Gemini 3 and later refuse a function call of the current Round that comes
// back without its thought signature. On the chat API the signature is in
// the call's extra_content, which here arrives in a later delta than the
// call's ID, and only the first of parallel calls has one. The call keeps
// it, and sends it back as it came.
func TestChatKeepsAndSendsBackACallsExtraContent(t *testing.T) {
	const extra = `{"google":{"thought_signature":"sig-A"}}`
	var (
		mu     sync.Mutex
		bodies []string
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(data))
		calls := len(bodies)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if calls == 1 {
			for _, chunk := range []string{
				`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"echo","arguments":""}}]}}]}`,
				`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{}"},"extra_content":` + extra + `}]}}]}`,
				`{"choices":[{"delta":{"tool_calls":[{"index":1,"id":"call_2","type":"function","function":{"name":"echo","arguments":"{}"}}]}}]}`,
				`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
				`[DONE]`,
			} {
				writeSSE(t, w, chunk)
			}
			return
		}
		for _, chunk := range textReply[APIChatCompletions] {
			writeSSE(t, w, chunk)
		}
	}))
	defer server.Close()
	client := newClientFor(t, wire.ChatCompletions{}, server.URL, modelOf(models.ModelFacts{}))
	live, err := core.NewSession(context.Background(), core.WithModel(client), core.WithTools(testkit.NewFakeTool("echo", "echoed")))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = live.Close(context.Background()) }()
	if _, err := live.Prompt(context.Background(), models.UserMessage("q")); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 2 {
		t.Fatalf("%d requests, want 2", len(bodies))
	}
	var second struct {
		Messages []struct {
			Role      string `json:"role"`
			ToolCalls []struct {
				ID           string          `json:"id"`
				ExtraContent json.RawMessage `json:"extra_content"`
			} `json:"tool_calls"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(bodies[1]), &second); err != nil {
		t.Fatal(err)
	}
	var calls []struct {
		ID           string          `json:"id"`
		ExtraContent json.RawMessage `json:"extra_content"`
	}
	for _, message := range second.Messages {
		if message.Role == "assistant" {
			calls = message.ToolCalls
		}
	}
	if len(calls) != 2 {
		t.Fatalf("replayed calls = %+v\n%s", calls, bodies[1])
	}
	if string(calls[0].ExtraContent) != extra {
		t.Errorf("the first call's extra_content = %s, want %s", calls[0].ExtraContent, extra)
	}
	if calls[1].ExtraContent != nil {
		t.Errorf("the second call got extra_content %s it never had", calls[1].ExtraContent)
	}
}

// drainFake reads a stream to its end and returns what it said and how it ended.
func drainFake(t *testing.T, client *wire.Client, request models.ModelRequest) ([]models.ModelEvent, error) {
	t.Helper()
	stream, err := client.Stream(context.Background(), request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	var events []models.ModelEvent
	for {
		event, err := stream.Recv(context.Background())
		if err != nil {
			return events, err
		}
		events = append(events, event)
		if event.Kind == models.ModelEventKindDone {
			return events, nil
		}
	}
}

func asModelError(t *testing.T, err error) *wire.Error {
	t.Helper()
	var gerr *wire.Error
	if !errors.As(err, &gerr) {
		t.Fatalf("err = %v, want a *wire.Error", err)
	}
	return gerr
}

// These tests point the Client at models/wiretest, which speaks each wire
// API from the providers' public documentation, so they check the Client's
// adaptation against the format and not against its own decoder.

func TestFakePlainReplyOnEachWireAPI(t *testing.T) {
	for _, wireAPI := range fakeWires {
		t.Run(wireAPI.name, func(t *testing.T) {
			fake, client := newFake(t, wireAPI)
			session, _ := newFakeSession(t, client)
			result, err := session.Prompt(context.Background(), models.UserMessage("hello"))
			if err != nil || result.Status != core.RunStatusCompleted || models.TextOf(*result.FinalMessage) != "fake: hello" {
				t.Fatalf("result = %+v, err = %v", result, err)
			}
			if got := fake.Requests(); len(got) != 1 || got[0].Outcome != "ok" || got[0].UserText != "hello" {
				t.Fatalf("requests = %+v", got)
			}
		})
	}
}

func TestFakeToolRoundTripOnEachWireAPI(t *testing.T) {
	for _, wireAPI := range fakeWires {
		t.Run(wireAPI.name, func(t *testing.T) {
			fake, client := newFake(t, wireAPI)
			session, _ := newFakeSession(t, client)
			result, err := session.Prompt(context.Background(), models.UserMessage("use-tool"))
			if err != nil || result.Status != core.RunStatusCompleted || models.TextOf(*result.FinalMessage) != "tool said: from-tool" {
				t.Fatalf("result = %+v, err = %v", result, err)
			}
			if got := fake.Requests(); len(got) != 2 {
				t.Fatalf("%d requests, want the call and the answer", len(got))
			}
		})
	}
}

func TestFakeMidstreamOverflowEndsTheRunWithContextOverflowAndKeepsTheText(t *testing.T) {
	for _, wireAPI := range fakeWires {
		t.Run(wireAPI.name, func(t *testing.T) {
			fake, client := newFake(t, wireAPI)
			session, recorder := newFakeSession(t, client)
			result, err := session.Prompt(context.Background(), models.UserMessage("an answer that runs out [quirk:overflow-midstream]"))
			if !models.IsCode(err, models.CodeContextOverflow) || result.Status != core.RunStatusFailed {
				t.Fatalf("result = %+v, err = %v", result, err)
			}
			if len(recorder.OfKind(core.EventKindReplyCutOff)) != 1 {
				t.Errorf("the text before the overflow is not kept as a cut-off reply: %v", recorder.Kinds())
			}
			if len(recorder.OfKind(core.EventKindModelRetried)) != 0 || len(fake.Requests()) != 1 {
				t.Errorf("an overflow was retried: %d requests", len(fake.Requests()))
			}
		})
	}
}

func TestFakeStreamCutAfterTextAndInArgumentsIsRetriedAndSucceeds(t *testing.T) {
	for _, wireAPI := range fakeWires {
		for _, tc := range []struct{ name, prompt, want string }{
			{"after text", "a question [quirk:cut-after-text]", "fake: a question"},
			{"in tool arguments", "use-tool [quirk:cut-in-args]", "tool said: from-tool"},
		} {
			t.Run(wireAPI.name+"/"+tc.name, func(t *testing.T) {
				fake, client := newFake(t, wireAPI)
				session, recorder := newFakeSession(t, client)
				result, err := session.Prompt(context.Background(), models.UserMessage(tc.prompt))
				if err != nil || result.Status != core.RunStatusCompleted || models.TextOf(*result.FinalMessage) != tc.want {
					t.Fatalf("result = %+v, err = %v", result, err)
				}
				if got := len(recorder.OfKind(core.EventKindModelRetried)); got != 1 {
					t.Fatalf("model_retried Events = %d: %v", got, recorder.Kinds())
				}
				requests := fake.Requests()
				if requests[0].Outcome != "cut" || !bytes.Equal(requests[0].Body, requests[1].Body) {
					t.Fatalf("the cut request was not sent again unchanged: %v / %v", requests[0].Outcome, requests[1].Outcome)
				}
			})
		}
	}
}

// A reasoning reply is kept by the Client and replayed in the tool loop, and
// the fake, which refuses a request that drops what the provider requires,
// accepts it. The same loop without the reasoning is refused.
func TestFakeReasoningIsReplayedAndTheFakeRefusesARequestThatDropsIt(t *testing.T) {
	refusals := map[string]string{
		wiretest.APIAnthropic: "Expected `thinking` or `redacted_thinking`",
		wiretest.APIResponses: "without its required 'reasoning' item",
		wiretest.APIChat:      "`reasoning_content` in the thinking mode must be passed back",
		wiretest.APIGemini:    "missing its required thought part",
	}
	for _, wireAPI := range fakeWires {
		t.Run(wireAPI.name, func(t *testing.T) {
			fake, client := newFake(t, wireAPI)
			session, _ := newFakeSession(t, client)
			prompt := "use-tool [quirk:reasoning]"
			result, err := session.Prompt(context.Background(), models.UserMessage(prompt))
			if err != nil || result.Status != core.RunStatusCompleted || models.TextOf(*result.FinalMessage) != "tool said: from-tool" {
				t.Fatalf("result = %+v, err = %v", result, err)
			}
			if !strings.Contains(models.ReasoningOf(session.Transcript().Messages()[1]), "thinking about: use-tool") {
				t.Fatalf("reasoning was not kept: %+v", session.Transcript().Messages()[1])
			}
			// The same loop, with the reasoning left out of the replay.
			messages := session.Transcript().Messages()
			var stripped []models.Message
			for _, message := range messages[:3] {
				kept := message
				kept.Parts = nil
				for _, part := range message.Parts {
					if part.Kind != models.ContentKindReasoning {
						kept.Parts = append(kept.Parts, part)
					}
				}
				stripped = append(stripped, kept)
			}
			_, err = client.Stream(context.Background(), models.ModelRequest{Messages: stripped, Tools: session.Tools()})
			if gerr := asModelError(t, err); gerr.StatusCode != http.StatusBadRequest || !strings.Contains(gerr.Message, refusals[wireAPI.name]) {
				t.Fatalf("a request without the reasoning: %v", err)
			}
			if n := len(fake.Requests()); n != 3 {
				t.Fatalf("%d requests", n)
			}
		})
	}
}

// Gotato sends a notice as a user turn on every wire API, so the fake sees
// no system or developer message in the middle, and accepts the user turns, two in a row on the way.
func TestFakeNoticeGoesAsAUserTurnOnEachWireAPI(t *testing.T) {
	for _, wireAPI := range fakeWires {
		t.Run(wireAPI.name, func(t *testing.T) {
			fake, client := newFake(t, wireAPI)
			notice := newNotice(models.NoticeSourceService, "time_away", "You were away for an hour.")
			_, err := drainFake(t, client, models.ModelRequest{SystemInstructions: "be brief", Messages: core.ForModel([]models.Message{
				models.UserMessage("first"), models.AssistantMessage("answer"), models.UserMessage("second"), notice})})
			if err != nil {
				t.Fatal(err)
			}
			got := fake.Requests()[0]
			if len(got.MidSystem) != 0 || !strings.Contains(fmt.Sprint(got.JSON), `<system:time_away>`) || got.UserText != "second" {
				t.Fatalf("mid-conversation %v, user text %q, body %s", got.MidSystem, got.UserText, got.Body)
			}
		})
	}
}
