package wire

import (
	"bytes"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// between scripts, per wire API that keeps the order of a reply, one that
// thinks, calls, says something and calls again.
var between = map[apiKind][]string{
	APIResponses: {
		`{"type":"response.output_item.done","output_index":0,"item":{"type":"reasoning","id":"rs_1","encrypted_content":"thought-1"}}`,
		`{"type":"response.output_item.done","output_index":1,"item":{"type":"function_call","id":"fc_1","call_id":"call-1","name":"echo","arguments":"{}"}}`,
		`{"type":"response.output_text.delta","output_index":2,"delta":"and now"}`,
		`{"type":"response.output_item.done","output_index":2,"item":{"type":"message","content":[{"type":"output_text","text":"and now"}]}}`,
		`{"type":"response.output_item.done","output_index":3,"item":{"type":"function_call","id":"fc_2","call_id":"call-2","name":"echo","arguments":"{}"}}`,
		`{"type":"response.completed","response":{"status":"completed"}}`,
	},
	APIAnthropicMessages: {
		`{"type":"message_start","message":{"usage":{"input_tokens":5,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"thought-1"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"call-1","name":"echo","input":{}}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"text","text":"and now"}}`,
		`{"type":"content_block_stop","index":2}`,
		`{"type":"content_block_start","index":3,"content_block":{"type":"tool_use","id":"call-2","name":"echo","input":{}}}`,
		`{"type":"content_block_stop","index":3}`,
		`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":7}}`,
		`{"type":"message_stop"}`,
	},
	APIGemini: {
		`{"candidates":[{"content":{"role":"model","parts":[{"text":"thought-1","thought":true}]}}]}`,
		`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"id":"call-1","name":"echo","args":{}},"thoughtSignature":"QQ=="}]}}]}`,
		`{"candidates":[{"content":{"role":"model","parts":[{"text":"and now"}]}}]}`,
		`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"id":"call-2","name":"echo","args":{}}}]},"finishReason":"STOP"}]}`,
	},
}

// A provider that checks what stood before a thinking block, or that pairs a
// call with the item before it, takes a reply back only in the order it wrote.
func TestAReplyGoesBackInTheOrderItCame(t *testing.T) {
	for api, lines := range between {
		t.Run(string(api), func(t *testing.T) {
			_, body := sentBack(t, api, lines)
			want := []string{"thought-1", "call-1", "and now", "call-2"}
			if got := orderSent(t, body, "and now", "call-1", "call-2", "thought-1"); !slices.Equal(got, want) {
				t.Errorf("sent back %q, want %q\n%s", got, want, body)
			}
		})
	}
}

// A reply whose reasoning is left out keeps the rest in order, and so does one
// whose blank text is.
func TestWhatIsLeftOutOfAReplyMovesNothing(t *testing.T) {
	reply := models.Message{Role: models.RoleAssistant, Parts: []models.ContentPart{
		{Kind: models.ContentKindReasoning, Text: "another model's"},
		{Kind: models.ContentKindText, Text: " ", AfterCalls: 1},
		{Kind: models.ContentKindText, Text: "and now", AfterCalls: 2},
	}, ToolCalls: []models.ToolCall{echoCall("call-1"), echoCall("call-2"), echoCall("call-3")}}
	request := models.ModelRequest{
		Messages: []models.Message{models.UserMessage("go"), reply, echoResult("call-1"), echoResult("call-2"), echoResult("call-3")},
		Tools:    []models.ToolSpec{{ID: "echo"}},
	}
	for api := range between {
		body, _, err := wireEncoders[api](modelOf(models.ModelFacts{}), request)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"call-1", "call-2", "and now", "call-3"}
		if got := orderSent(t, body, "and now", "call-1", "call-2", "call-3"); !slices.Equal(got, want) {
			t.Errorf("%s: sent back %q, want %q", api, got, want)
		}
	}
}

// orderSent is marks in the order a request first holds them. It needs all of
// them.
func orderSent(t *testing.T, body []byte, marks ...string) []string {
	t.Helper()
	for _, mark := range marks {
		if !bytes.Contains(body, []byte(mark)) {
			t.Fatalf("the request has no %q: %s", mark, body)
		}
	}
	slices.SortFunc(marks, func(a, b string) int {
		return bytes.Index(body, []byte(a)) - bytes.Index(body, []byte(b))
	})
	return marks
}
