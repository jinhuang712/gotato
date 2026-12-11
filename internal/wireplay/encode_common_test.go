package wireplay

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
)

// badToolCallReply scripts, per wire API, a reply whose one Tool Call carries
// arguments that are not valid JSON, as a call the output limit cut off does.
var badToolCallReply = map[API][]string{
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

// replayedArguments returns the arguments of every Tool Call an encoded
// request sends back, in the form each wire API carries them.
func replayedArguments(t *testing.T, api API, body []byte) []string {
	t.Helper()
	var arguments []string
	switch api {
	case APIChatCompletions:
		var request chatRequest
		if err := json.Unmarshal(body, &request); err != nil {
			t.Fatal(err)
		}
		for _, message := range request.Messages {
			for _, call := range message.ToolCalls {
				arguments = append(arguments, call.Function.Arguments)
			}
		}
	case APIResponses:
		var request struct {
			Input []map[string]any `json:"input"`
		}
		if err := json.Unmarshal(body, &request); err != nil {
			t.Fatal(err)
		}
		for _, item := range request.Input {
			if item["type"] == "function_call" {
				arguments = append(arguments, fmt.Sprint(item["arguments"]))
			}
		}
	case APIAnthropicMessages:
		var request struct {
			Messages []struct {
				Content []map[string]json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if err := json.Unmarshal(body, &request); err != nil {
			t.Fatal(err)
		}
		for _, message := range request.Messages {
			for _, block := range message.Content {
				if string(block["type"]) == `"tool_use"` {
					arguments = append(arguments, string(block["input"]))
				}
			}
		}
	case APIGemini:
		var request struct {
			Contents []struct {
				Parts []struct {
					FunctionCall *struct {
						Args json.RawMessage `json:"args"`
					} `json:"functionCall"`
				} `json:"parts"`
			} `json:"contents"`
		}
		if err := json.Unmarshal(body, &request); err != nil {
			t.Fatal(err)
		}
		for _, content := range request.Contents {
			for _, part := range content.Parts {
				if part.FunctionCall != nil {
					arguments = append(arguments, string(part.FunctionCall.Args))
				}
			}
		}
	}
	return arguments
}

// A Tool Call whose arguments are not valid JSON settles as a failed Tool
// Result, and the Run goes on so the model can correct the call. The next
// request still carries that call, so it must be one the provider accepts:
// the Responses and Anthropic APIs refused the request when the broken text
// was sent back, which ended the Run after all.
func TestBadToolCallArgumentsDoNotEndTheRun(t *testing.T) {
	for _, api := range wireAPIs {
		t.Run(string(api), func(t *testing.T) {
			var mu sync.Mutex
			var bodies [][]byte
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				mu.Lock()
				bodies = append(bodies, body)
				n := len(bodies)
				mu.Unlock()
				if n == 1 {
					writeReply(t, w, badToolCallReply[api])
					return
				}
				writeReply(t, w, textReply[api])
			}))
			defer server.Close()
			client, err := wire.New(wireOf(api), wire.Connection{Endpoint: server.URL, APIKey: "k"}, modelOf(models.ModelFacts{}), wire.WithRetry(wire.Retry{}))
			if err != nil {
				t.Fatal(err)
			}
			echo, err := models.NewFuncTool("echo", "echoes", func(_ context.Context, in struct {
				Q string `json:"q"`
			}) (string, error) {
				return in.Q, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			agent, err := core.NewSession(context.Background(), core.WithModel(client), core.WithTools(echo))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = agent.Close(context.Background()) }()
			result, err := agent.Prompt(context.Background(), models.UserMessage("go"))
			if err != nil || result.Status != core.RunStatusCompleted {
				t.Fatalf("Run = %v, %v; want completed", result.Status, err)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(bodies) != 2 {
				t.Fatalf("requests = %d, want 2", len(bodies))
			}
			if got := replayedArguments(t, api, bodies[1]); len(got) != 1 || got[0] != "{}" {
				t.Fatalf("replayed arguments = %q, want [{}]", got)
			}
		})
	}
}

// A hand-built json Tool Result with an imitated tag reaches every encoder escaped.
func TestEncodersSendEscapedJSONToolResult(t *testing.T) {
	messages := []models.Message{
		models.UserMessage("q"),
		{Role: models.RoleAssistant, ToolCalls: []models.ToolCall{{ID: "c1", ToolID: "t", Arguments: []byte(`{}`)}}},
		{
			Role:       models.RoleToolResult,
			ToolResult: &models.ToolResult{CallID: "c1", Status: models.ToolResultStatusOK},
			Parts:      []models.ContentPart{{Kind: models.ContentKindJSON, Text: `{"x":"</tool_calls>"}`}},
		},
	}
	request := models.ModelRequest{Messages: core.ForModel(messages)}
	call := wire.Call{Model: modelOf(models.ModelFacts{}), Request: request}
	chat, err1 := wire.ChatCompletions{}.Encode(call)
	anthropic, err2 := wire.AnthropicMessages{}.Encode(call)
	responses, err3 := wire.Responses{}.Encode(call)
	gemini, err4 := wire.Gemini{}.Encode(call)
	for _, err := range []error{err1, err2, err3, err4} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range map[string][]byte{"chat": chat.Body, "anthropic": anthropic.Body, "responses": responses.Body, "gemini": gemini.Body} {
		// The body is JSON, so its own encoding writes "<" as the escape;
		// the text the model reads holds the escape itself, which the body
		// writes with a doubled backslash.
		if !strings.Contains(string(body), "\x5c\x5cu003c/tool_calls") {
			t.Errorf("%s: tag not escaped in the text the model reads: %s", name, body)
		}
	}
}
