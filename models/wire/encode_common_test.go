package wire

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// replayedArguments returns the arguments of every Tool Call an encoded
// request sends back, in the form each wire API carries them.
func replayedArguments(t *testing.T, api apiKind, body []byte) []string {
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

// Every wire API sends a past call's arguments back as they were when they
// are a JSON object, and as {} otherwise.
func TestReplayedArgumentsAreAlwaysAJSONObject(t *testing.T) {
	cases := map[string]string{
		`{"q":"ab"}`: `{"q":"ab"}`,
		`{"q":"ab`:   `{}`,
		``:           `{}`,
		`null`:       `{}`,
		`[1]`:        `{}`,
	}
	for _, api := range wireAPIs {
		for sent, want := range cases {
			call := models.AssistantMessage("")
			call.ToolCalls = []models.ToolCall{{ID: "call_1", ToolID: "echo", Arguments: []byte(sent)}}
			result := models.Message{Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: "call_1", Status: models.ToolResultStatusFailed, SafeError: "bad"}}
			request := models.ModelRequest{
				Messages: []models.Message{models.UserMessage("go"), call, result},
				Tools:    []models.ToolSpec{{ID: "echo"}},
			}
			body, _, err := wireEncoders[api](modelOf(models.ModelFacts{}), request)
			if err != nil {
				t.Fatalf("%s, arguments %q: %v", api, sent, err)
			}
			got := replayedArguments(t, api, body)
			if len(got) != 1 || strings.ReplaceAll(got[0], " ", "") != want {
				t.Errorf("%s, arguments %q: replayed %q, want %s", api, sent, got, want)
			}
		}
	}
}

func TestConvertMessageToolResultKeepsJSONContent(t *testing.T) {
	message := models.Message{
		Role:       models.RoleToolResult,
		ToolResult: &models.ToolResult{CallID: "c1", Status: models.ToolResultStatusOK},
		Parts:      []models.ContentPart{{Kind: models.ContentKindJSON, Text: `{"summary":"sunny"}`}},
	}
	wire := chatToolResult(readied(t, message, nil))
	if wire.Role != "tool" || wire.Content != `{"summary":"sunny"}` || wire.ToolCallID != "c1" {
		t.Fatalf("wire = %+v", wire)
	}
}

func TestConvertMessageToolResultFallsBackToSafeError(t *testing.T) {
	message := models.Message{
		Role:       models.RoleToolResult,
		ToolResult: &models.ToolResult{CallID: "c1", Status: models.ToolResultStatusFailed, SafeError: "upstream is down"},
	}
	wire := chatToolResult(readied(t, message, nil))
	if wire.Content != "upstream is down" {
		t.Fatalf("content = %q", wire.Content)
	}
}

// A Message's RunID is a record. No wire API may send it: the request bytes
// are the same with a RunID and without, whatever the encoder is given.
func TestRunIDNeverReachesAWireRequest(t *testing.T) {
	build := func(runID models.RunID) models.ModelRequest {
		user := models.UserMessage("go")
		call := models.AssistantMessage("calling")
		call.ToolCalls = []models.ToolCall{{ID: "call_1", ToolID: "echo", Arguments: []byte(`{"q":"x"}`)}}
		echoed := []models.ContentPart{{Kind: models.ContentKindText, Text: "x"}}
		result := models.Message{Role: models.RoleToolResult, Parts: echoed,
			ToolResult: &models.ToolResult{CallID: "call_1", Status: models.ToolResultStatusOK, Content: echoed}}
		reply := models.AssistantMessage("done")
		messages := []models.Message{user, call, result, reply}
		for i := range messages {
			messages[i].ID = models.MessageID("m" + string(rune('0'+i)))
			messages[i].RunID = runID
		}
		return models.ModelRequest{Messages: messages, Tools: []models.ToolSpec{{ID: "echo"}}}
	}
	for api, encode := range wireEncoders {
		t.Run(string(api), func(t *testing.T) {
			with, _, err := encode(modelOf(models.ModelFacts{}), build("run-secret-7"))
			if err != nil {
				t.Fatal(err)
			}
			without, _, err := encode(modelOf(models.ModelFacts{}), build(""))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(with), "run-secret") || strings.Contains(string(with), "run_id") {
				t.Fatalf("the request carries a RunID: %s", with)
			}
			if !bytes.Equal(with, without) {
				t.Fatalf("a RunID changed the request bytes:\n%s\n%s", with, without)
			}
		})
	}
}

// The Responses encoder sends no instruction and no verbosity of its own: a
// request without them says nothing about either.
func TestResponsesEncoderInventsNoInstructionOrVerbosity(t *testing.T) {
	client, err := New(Responses{}, Connection{Endpoint: "http://127.0.0.1:1/v1/responses", APIKey: "k"}, modelOf(models.ModelFacts{}))
	if err != nil {
		t.Fatal(err)
	}
	body, _, err := Responses{}.encodeRequest(client.Config(), models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}})
	if err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	if err := json.Unmarshal(body, &sent); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"instructions", "text"} {
		if value, ok := sent[key]; ok {
			t.Errorf("request carries %s = %v that nobody asked for", key, value)
		}
	}
}

// Chat Completions sends the effort when it is told to, and refuses a summary
// all the same.
func TestChatSendsTheEffortItIsToldTo(t *testing.T) {
	encode := func(sampling models.Sampling) (*Request, error) {
		return ChatCompletions{SendEffort: true}.Encode(Call{
			Model:   modelOf(models.ModelFacts{}),
			Request: models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}, Sampling: sampling},
		})
	}
	request, err := encode(models.Sampling{ReasoningEffort: "high"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(request.Body), `"reasoning_effort":"high"`) {
		t.Errorf("the body has no effort: %s", request.Body)
	}
	if _, err := encode(models.Sampling{ReasoningEffort: "high", ReasoningSummary: "auto"}); !models.IsCode(err, models.CodeNotSupported) {
		t.Errorf("a summary: err = %v, want not_supported", err)
	}
}

// ReasoningEffort and ReasoningSummary are sent where the wire can carry them
// and refused with not_supported where it cannot, never ignored. Anthropic
// Messages carries the effort and not the summary.
func TestReasoningSettingsAreSentOrRefused(t *testing.T) {
	cases := []struct {
		name    string
		api     apiKind
		config  models.Sampling
		refused bool
	}{
		{"responses effort", APIResponses, models.Sampling{ReasoningEffort: "high"}, false},
		{"responses summary alone", APIResponses, models.Sampling{ReasoningSummary: "detailed"}, false},
		{"chat effort", APIChatCompletions, models.Sampling{ReasoningEffort: "high"}, true},
		{"chat summary", APIChatCompletions, models.Sampling{ReasoningSummary: "auto"}, true},
		{"anthropic effort", APIAnthropicMessages, models.Sampling{ReasoningEffort: "high"}, false},
		{"anthropic effort with a summary", APIAnthropicMessages, models.Sampling{ReasoningEffort: "high", ReasoningSummary: "auto"}, true},
		{"anthropic summary", APIAnthropicMessages, models.Sampling{ReasoningSummary: "auto"}, true},
		{"chat none", APIChatCompletions, models.Sampling{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var sent map[string]any
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewDecoder(r.Body).Decode(&sent)
				if tc.api == APIAnthropicMessages {
					writeSSE(t, w, `{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`)
					writeSSE(t, w, `{"type":"message_stop"}`)
					return
				}
				writeSSE(t, w, `{"type":"response.completed","response":{"status":"completed"}}`)
			}))
			defer server.Close()
			client, err := New(wireOf(tc.api), Connection{Endpoint: server.URL, APIKey: "k"}, modelOf(models.ModelFacts{}))
			if err != nil {
				t.Fatal(err)
			}
			stream, err := client.Stream(context.Background(), models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}, Sampling: tc.config})
			if tc.refused {
				if !models.IsCode(err, models.CodeNotSupported) {
					t.Fatalf("err = %v, want not_supported", err)
				}
				if sent != nil {
					t.Fatalf("a request was sent: %v", sent)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			_ = stream.Close()
			if tc.api == APIResponses {
				if sent["reasoning"] == nil {
					t.Fatalf("reasoning not sent: %v", sent)
				}
			}
			if tc.api == APIAnthropicMessages {
				config, _ := sent["output_config"].(map[string]any)
				if config["effort"] != tc.config.ReasoningEffort {
					t.Fatalf("output_config = %v, want the effort %q", sent["output_config"], tc.config.ReasoningEffort)
				}
			}
		})
	}
}

// A Tool whose InputSchema is not JSON is refused by every encoder, and is not
// sent with a substitute schema.
func TestAToolWithAnInvalidSchemaIsRefused(t *testing.T) {
	request := models.ModelRequest{
		Messages: []models.Message{models.UserMessage("hi")},
		Tools:    []models.ToolSpec{{ID: "orders.lookup", InputSchema: []byte(`{not json`)}},
	}
	for api, encode := range wireEncoders {
		if _, _, err := encode(modelOf(models.ModelFacts{}), request); err == nil || !strings.Contains(err.Error(), "invalid InputSchema") {
			t.Errorf("%s: err = %v, want an invalid InputSchema refusal", api, err)
		}
	}
}
