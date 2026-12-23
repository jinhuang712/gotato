package wire

import (
	"encoding/json"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// sentBack is the body of the request that follows a reply read from lines:
// the prompt, the reply and a result for each of its calls.
func sentBack(t *testing.T, api apiKind, lines []string) (models.Message, []byte) {
	t.Helper()
	reply := replyOf(t, newDecoderFor(api), lines)
	messages := []models.Message{models.UserMessage("go"), reply}
	for _, call := range reply.ToolCalls {
		messages = append(messages, echoResult(string(call.ID)))
	}
	body, _, err := wireEncoders[api](modelOf(models.ModelFacts{}), models.ModelRequest{Messages: messages, Tools: []models.ToolSpec{{ID: "echo"}}})
	if err != nil {
		t.Fatal(err)
	}
	return reply, body
}

// chatReplySentBack is the assistant message of the chat request that follows a
// reply read from lines.
func chatReplySentBack(t *testing.T, lines []string) chatMessage {
	t.Helper()
	_, body := sentBack(t, APIChatCompletions, lines)
	var request chatRequest
	if err := json.Unmarshal(body, &request); err != nil {
		t.Fatal(err)
	}
	return request.Messages[1]
}

// brokenCall scripts, per wire API, a reply whose one Tool Call carries
// arguments that are no JSON object, as a call the output limit cut off does.
var brokenCall = map[apiKind][]string{
	APIChatCompletions: {
		`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"echo","arguments":"{\"q\":\"ab"}}]}}]}`,
		`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
		`[DONE]`,
	},
	APIResponses: {
		`{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"echo"}}`,
		`{"type":"response.function_call_arguments.delta","output_index":0,"delta":"{\"q\":\"ab"}`,
		`{"type":"response.output_item.done","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"echo","arguments":"{\"q\":\"ab"}}`,
		`{"type":"response.completed","response":{"status":"completed"}}`,
	},
	APIAnthropicMessages: {
		`{"type":"message_start","message":{"usage":{"input_tokens":5,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_1","name":"echo","input":{}}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"q\":\"ab"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":7}}`,
		`{"type":"message_stop"}`,
	},
	APIGemini: {
		`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"id":"call_1","name":"echo","args":"{\"q\":\"ab"}}]},"finishReason":"STOP"}]}`,
	},
}

// Broken arguments are no fault of the stream: the call is read as the model
// wrote it, so the caller can answer it with a failed Tool Result. The next
// request still carries that call, and the Responses and Anthropic APIs refuse
// one whose arguments are broken, so it goes back with none.
func TestACallWithBrokenArgumentsIsReadAndGoesBackWithNone(t *testing.T) {
	for _, api := range wireAPIs {
		t.Run(string(api), func(t *testing.T) {
			reply, body := sentBack(t, api, brokenCall[api])
			if len(reply.ToolCalls) != 1 || reply.ToolCalls[0].ToolID != "echo" || isJSONObject(reply.ToolCalls[0].Arguments) {
				t.Fatalf("calls = %+v, want one to echo with its broken arguments", reply.ToolCalls)
			}
			if got := replayedArguments(t, api, body); len(got) != 1 || got[0] != "{}" {
				t.Fatalf("replayed arguments = %q, want [{}]", got)
			}
		})
	}
}

// answeredBy scripts, per wire API, a reply in which the provider reports
// another model than the one requested, as a gateway with fallbacks does.
var answeredBy = map[apiKind][]string{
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

// A reply names the model its provider reports, so a caller behind a gateway
// knows which model answered.
func TestAReplyNamesTheModelThatAnswered(t *testing.T) {
	for _, api := range wireAPIs {
		if reply := replyOf(t, newDecoderFor(api), answeredBy[api]); reply.Model != "fallback-model" || models.TextOf(reply) != "ok" {
			t.Errorf("%s: reply = %+v, want the text ok of fallback-model", api, reply)
		}
	}
}

// Gemini 3 and later refuse a function call of the current Round that comes
// back without its thought signature. On the chat API the signature is in
// the call's extra_content, which here arrives in a later delta than the
// call's ID, and only the first of parallel calls has one. The call keeps
// it, and goes back with it as it came.
func TestChatSendsACallsExtraContentBackAsItCame(t *testing.T) {
	const extra = `{"google":{"thought_signature":"sig-A"}}`
	calls := chatReplySentBack(t, []string{
		`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"echo","arguments":""}}]}}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{}"},"extra_content":` + extra + `}]}}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"index":1,"id":"call_2","type":"function","function":{"name":"echo","arguments":"{}"}}]}}]}`,
		`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
		`[DONE]`,
	}).ToolCalls
	if len(calls) != 2 {
		t.Fatalf("calls sent back = %+v, want 2", calls)
	}
	if string(calls[0].ExtraContent) != extra {
		t.Errorf("the first call's extra_content = %s, want %s", calls[0].ExtraContent, extra)
	}
	if calls[1].ExtraContent != nil {
		t.Errorf("the second call got extra_content %s it never had", calls[1].ExtraContent)
	}
}

// DeepSeek refuses a request that leaves out the reasoning_content of an
// earlier reply. The deltas of a reply's reasoning_content are its reasoning,
// which goes back in that field and never in the content.
func TestChatSendsReasoningContentBackApartFromTheText(t *testing.T) {
	sent := chatReplySentBack(t, []string{
		`{"choices":[{"delta":{"reasoning_content":"think "}}]}`,
		`{"choices":[{"delta":{"reasoning_content":"hard"}}]}`,
		`{"choices":[{"delta":{"content":"answer"}}]}`,
		`{"choices":[{"delta":{},"finish_reason":"stop"}]}`,
		`[DONE]`,
	})
	if sent.Role != "assistant" || sent.ReasoningContent != "think hard" || sent.Content != "answer" {
		t.Fatalf("the reply goes back as %+v", sent)
	}
}
