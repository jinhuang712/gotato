package wire

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wiretest"
)

// ToolCall.Signature belongs to the wire API that streamed the call. A
// Session that moves to another wire API must not send one wire API's
// artifact as the other's: a Responses item ID is not extra_content, and
// extra_content is not an item ID.
func TestACallsSignatureStaysWithItsWireAPI(t *testing.T) {
	request := func(signature string) models.ModelRequest {
		return models.ModelRequest{Messages: []models.Message{
			models.UserMessage("q"),
			{Role: models.RoleAssistant, ToolCalls: []models.ToolCall{{ID: "call_1", ToolID: "echo", Arguments: []byte(`{}`), Signature: []byte(signature)}}},
			echoResult("call_1"),
		}}
	}
	chat, _, err := ChatCompletions{}.encodeRequest(modelOf(models.ModelFacts{}), request("fc_1"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(chat), "extra_content") || strings.Contains(string(chat), "fc_1") {
		t.Errorf("a Responses item ID went out on the chat API:\n%s", chat)
	}
	responses, _, err := encodeResponsesRequest(modelOf(models.ModelFacts{}), request(`{"google":{"thought_signature":"sig-A"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(responses), "sig-A") {
		t.Errorf("chat extra_content went out as a Responses item ID:\n%s", responses)
	}
	geminiFromResponses, _, err := encodeGeminiRequest(modelOf(models.ModelFacts{}), request("fc_1"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(geminiFromResponses), "fc_1") {
		t.Errorf("a Responses item ID went out on Gemini:\n%s", geminiFromResponses)
	}
	if !strings.Contains(string(geminiFromResponses), `"thoughtSignature":"skip_thought_signature_validator"`) {
		t.Errorf("an unsigned cross-model tool call did not carry the skip validator on Gemini:\n%s", geminiFromResponses)
	}
}

// The pieces of a call's arguments come together to one call to the Tool the
// request offered, whatever name the provider knows it by.
func TestAWireReassemblesAToolCall(t *testing.T) {
	name := providerFunctionName("demo.echo")
	for _, tc := range []struct {
		api   apiKind
		lines []string
		want  models.ToolCall
		stop  models.StopReason
	}{
		{APIChatCompletions, []string{
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"` + name + `","arguments":"{\"value\":"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"x\"}"}}]},"finish_reason":"tool_calls"}]}`,
			`[DONE]`,
		}, models.ToolCall{ID: "call_1"}, models.StopReasonToolCalls},
		{APIResponses, []string{
			`{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"` + name + `"}}`,
			`{"type":"response.function_call_arguments.delta","output_index":0,"delta":"{\"value\":"}`,
			`{"type":"response.function_call_arguments.delta","output_index":0,"delta":"\"x\"}"}`,
			`{"type":"response.output_item.done","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"` + name + `","arguments":"{\"value\":\"x\"}"}}`,
			`{"type":"response.completed","response":{"status":"completed"}}`,
		}, models.ToolCall{ID: "call_1", Signature: []byte("fc_1")}, models.StopReasonEndTurn},
	} {
		t.Run(string(tc.api), func(t *testing.T) {
			stream := streamOf(t, wireOf(tc.api), toolsOf("demo.echo"), tc.lines)
			wantOpened(t, stream, "demo.echo")
			events, err := collectEvents(t, stream)
			if err != nil || len(events) != 2 || events[0].Kind != models.ModelEventKindToolCall || events[0].ToolCall == nil {
				t.Fatalf("events = %+v, err = %v, want the call and the end", events, err)
			}
			if call := events[0].ToolCall; call.ID != tc.want.ID || !bytes.Equal(call.Signature, tc.want.Signature) || call.ToolID != "demo.echo" || string(call.Arguments) != `{"value":"x"}` {
				t.Fatalf("tool call = %+v", call)
			}
			if done := events[1]; done.Kind != models.ModelEventKindDone || done.StopReason != tc.stop {
				t.Fatalf("done event = %+v", done)
			}
		})
	}
}

// A finish reason the decoder does not know, and a call it cannot name, fail
// the stream with model_protocol_failure; neither is a clean end of turn.
func TestUnknownFinishAndUnnamedCallFailTheStream(t *testing.T) {
	cases := []struct {
		name   string
		api    apiKind
		frames []string
	}{
		{"chat unknown finish_reason", APIChatCompletions, []string{
			`{"choices":[{"delta":{"content":"par"}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"insufficient_system_resource"}]}`, `[DONE]`}},
		{"anthropic pause_turn", APIAnthropicMessages, []string{
			`{"type":"message_start","message":{"usage":{}}}`,
			`{"type":"message_delta","delta":{"stop_reason":"pause_turn"},"usage":{"output_tokens":1}}`,
			`{"type":"message_stop"}`}},
		{"anthropic unknown stop_reason", APIAnthropicMessages, []string{
			`{"type":"message_start","message":{"usage":{}}}`,
			`{"type":"message_delta","delta":{"stop_reason":"brand_new"},"usage":{"output_tokens":1}}`,
			`{"type":"message_stop"}`}},
		{"responses unknown status", APIResponses, []string{
			`{"type":"response.completed","response":{"status":"queued"}}`}},
		{"responses call without call_id", APIResponses, []string{
			`{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","name":"echo"}}`,
			`{"type":"response.function_call_arguments.done","output_index":0,"arguments":"{}"}`,
			`{"type":"response.completed","response":{"status":"completed"}}`}},
		{"responses call without call_id, whole", APIResponses, []string{
			`{"type":"response.output_item.done","output_index":0,"item":{"type":"function_call","id":"fc_1","name":"echo","arguments":"{}"}}`,
			`{"type":"response.completed","response":{"status":"completed"}}`}},
		{"responses call without name", APIResponses, []string{
			`{"type":"response.function_call_arguments.delta","output_index":0,"delta":"{}"}`,
			`{"type":"response.completed","response":{"status":"completed"}}`}},
		{"gemini unknown finishReason", APIGemini, []string{
			`{"candidates":[{"content":{"role":"model","parts":[{"text":"par"}]},"finishReason":"UNKNOWN_REASON"}]}`}},
		{"gemini call without name", APIGemini, []string{
			`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"args":{}}}]}}]}`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			events, err := collectEvents(t, streamOf(t, wireOf(tc.api), hello(), tc.frames, WithRetry(Retry{})))
			if !models.IsCode(err, models.CodeModelProtocolFailure) {
				t.Fatalf("err = %v, want model_protocol_failure; events = %v", err, events)
			}
			for _, event := range events {
				if event.Kind == models.ModelEventKindDone {
					t.Fatalf("the stream ended cleanly: %+v", event)
				}
			}
		})
	}
}

// A server that sends "finish_reason": "" on a chunk that is not the last has
// not finished: a stream cut after such a chunk is cut, not a complete reply.
func TestEmptyFinishReasonIsNotAFinish(t *testing.T) {
	events, err := collectEvents(t, streamOf(t, ChatCompletions{}, hello(),
		[]string{`{"choices":[{"delta":{"content":"The answer is fo"},"finish_reason":""}]}`}, WithRetry(Retry{})))
	var coded *Error
	if !errors.As(err, &coded) || !coded.Retryable() {
		t.Fatalf("err = %v after %d events, want a retryable cut-stream Error", err, len(events))
	}
	for _, event := range events {
		if event.Kind == models.ModelEventKindDone {
			t.Fatalf("a stream cut after an empty finish_reason ended as Done %q", event.StopReason)
		}
	}
}

// These tests point the Client at models/wiretest, which speaks each wire
// API from the providers' public documentation, so they check the Client's
// adaptation against the format and not against its own decoder.

// drainFake reads a stream to its end and returns what it said and how it ended.
func drainFake(t *testing.T, client *Client, request models.ModelRequest) ([]models.ModelEvent, error) {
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

func asModelError(t *testing.T, err error) *Error {
	t.Helper()
	var gerr *Error
	if !errors.As(err, &gerr) {
		t.Fatalf("err = %v, want a *wire.Error", err)
	}
	return gerr
}

func TestFakeCachedTokensAreCountedFromEachProvidersField(t *testing.T) {
	for _, wire := range fakeWires {
		t.Run(wire.name, func(t *testing.T) {
			_, client := newFake(t, wire)
			prompt := strings.Repeat("a long prompt ", 400) + "[quirk:cached=1200]"
			events, err := drainFake(t, client, models.ModelRequest{Messages: []models.Message{models.UserMessage(prompt)}})
			if err != nil {
				t.Fatal(err)
			}
			var usage models.Usage
			for _, event := range events {
				if event.Kind == models.ModelEventKindUsage {
					usage = event.Usage
				}
			}
			if usage.CacheReadTokens != 1200 || usage.InputTokens < usage.CacheReadTokens || usage.OutputTokens == 0 {
				t.Fatalf("usage = %+v", usage)
			}
			t.Logf("%s: %+v", wire.name, usage)
		})
	}
}

func TestFakeRefusalAsTooLongIsContextOverflowOnEachWireAPI(t *testing.T) {
	limits := map[string]int{wiretest.APIAnthropic: 200000, wiretest.APIResponses: 0, wiretest.APIChat: 200000, wiretest.APIGemini: 200000}
	for _, wire := range fakeWires {
		t.Run(wire.name, func(t *testing.T) {
			fake, client := newFake(t, wire)
			_, err := client.Stream(context.Background(), models.ModelRequest{Messages: []models.Message{models.UserMessage("hi [quirk:overflow]")}})
			gerr := asModelError(t, err)
			if !gerr.ContextOverflow() || gerr.Retryable() || gerr.StatusCode != http.StatusBadRequest {
				t.Fatalf("error = %+v", gerr)
			}
			if gerr.ContextLimit() != limits[wire.name] {
				t.Errorf("ContextLimit = %d, want %d (%q)", gerr.ContextLimit(), limits[wire.name], gerr.Message)
			}
			if n := len(fake.Requests()); n != 1 {
				t.Fatalf("%d requests: a refusal is not retried", n)
			}
		})
	}
}

func TestFakeMaxTokensAloneTooLargeIsNotAnOverflow(t *testing.T) {
	for _, wire := range fakeWires {
		t.Run(wire.name, func(t *testing.T) {
			_, client := newFake(t, wire, wiretest.WithMaxOutput(1000))
			_, err := client.Stream(context.Background(), models.ModelRequest{
				Messages: []models.Message{models.UserMessage("hi")}, Sampling: models.Sampling{MaxTokens: 99999}})
			gerr := asModelError(t, err)
			if gerr.ContextOverflow() || gerr.StatusCode != http.StatusBadRequest || !strings.Contains(gerr.Message, "99999") {
				t.Fatalf("error = %+v", gerr)
			}
		})
	}
}

func TestFakeRequestPastTheWindowIsContextOverflow(t *testing.T) {
	for _, wire := range fakeWires {
		t.Run(wire.name, func(t *testing.T) {
			_, client := newFake(t, wire, wiretest.WithWindow(200))
			_, err := client.Stream(context.Background(), models.ModelRequest{Messages: []models.Message{models.UserMessage(strings.Repeat("word ", 400))}})
			if gerr := asModelError(t, err); !gerr.ContextOverflow() {
				t.Fatalf("error = %+v", gerr)
			}
		})
	}
}

func TestFakeResponsesFailedEventWithAnOverflowCodeIsAnOverflow(t *testing.T) {
	_, client := newFake(t, fakeWires[1])
	_, err := drainFake(t, client, models.ModelRequest{Messages: []models.Message{models.UserMessage("hi [quirk:overflow-midstream=failed]")}})
	var overflow interface{ ContextOverflow() bool }
	if !errors.As(err, &overflow) || !overflow.ContextOverflow() {
		t.Fatalf("err = %v", err)
	}
}

// An error the provider sends in place of a chunk is an error, not a stream
// that was cut: it is not sent again, and one that names an overflow says so.
func TestChatErrorInTheMiddleOfAStreamIsNotRetried(t *testing.T) {
	url, calls := playing(t, replying(t, textReply[APIChatCompletions][0], `{"error":{"message":"The server had an error","type":"server_error","code":null}}`))
	_, err := drainFake(t, chatClientAt(t, url), hello())
	if failure := asModelError(t, err); !strings.Contains(failure.Error(), "The server had an error") || failure.ContextOverflow() || calls.Load() != 1 {
		t.Fatalf("err = %v after %d requests", err, calls.Load())
	}
}
