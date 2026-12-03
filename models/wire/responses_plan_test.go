package wire

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// planRequest is a request that would carry every field a ChatGPT plan
// refuses: tools, deferred tools, an output cap, a temperature and a cache
// retention, with instructions and a notice.
func planRequest() models.ModelRequest {
	temperature := 0.5
	return models.ModelRequest{
		SystemInstructions: "be brief",
		Messages:           []models.Message{models.UserMessage("hi"), {Role: models.RoleNotice, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "a notice"}}}},
		Tools:              []models.ToolSpec{{ID: "demo.echo", InputSchema: []byte(`{"type":"object"}`)}},
		UnloadedTools:      []models.ToolSpec{{ID: "demo.later", InputSchema: []byte(`{"type":"object"}`)}},
		Sampling:           models.Sampling{MaxTokens: 1000, Temperature: &temperature},
	}
}

// A Responses wire with ChatGPTPlan sends what a ChatGPT plan takes: store
// false and stream true, the instructions in instructions, the tools in an
// additional_tools item at the head of the input, and none of the fields the
// plan refuses.
func TestAChatGPTPlanRequestCarriesOnlyWhatThePlanTakes(t *testing.T) {
	bodies := make(chan map[string]any, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("body: %v", err)
		}
		bodies <- body
		writeSSE(t, w, `{"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":1,"output_tokens":1}}}`)
	}))
	defer server.Close()
	model := modelOf(models.ModelFacts{CacheRetention: responsesCacheTTL})
	client := newClientFor(t, Responses{ChatGPTPlan: true}, server.URL, model)
	stream, err := client.Stream(context.Background(), planRequest())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	if _, err := collectEvents(t, stream); err != nil {
		t.Fatal(err)
	}
	body := <-bodies
	if body["store"] != false || body["stream"] != true || body["instructions"] != "be brief" {
		t.Errorf("store, stream, instructions = %v %v %v", body["store"], body["stream"], body["instructions"])
	}
	for _, refused := range []string{"tools", "max_output_tokens", "temperature", "prompt_cache_options", "prompt_cache_retention",
		"tool_choice", "parallel_tool_calls", "metadata", "top_p", "truncation", "user", "max_tool_calls", "previous_response_id"} {
		if _, ok := body[refused]; ok {
			t.Errorf("the request carries %s", refused)
		}
	}
	input, _ := body["input"].([]any)
	if len(input) == 0 {
		t.Fatalf("input = %v", body["input"])
	}
	head, _ := input[0].(map[string]any)
	tools, _ := head["tools"].([]any)
	if head["type"] != "additional_tools" || len(tools) != 1 {
		t.Fatalf("the first input item = %v, want additional_tools with the tool of Tools alone (the list form)", head)
	}
	for _, tool := range tools {
		if tool.(map[string]any)["type"] != "function" {
			t.Errorf("a tool = %v, want a function (the plan takes no tool_search)", tool)
		}
	}
	for _, item := range input {
		if m, _ := item.(map[string]any); m["role"] == "system" {
			t.Errorf("an input item is a system message: %v", m)
		}
	}
}

// Without ChatGPTPlan the same request keeps its top-level tools and its
// sampling fields.
func TestAResponsesRequestWithoutThePlanIsUnchanged(t *testing.T) {
	body, _, err := encodeResponsesRequest(modelOf(models.ModelFacts{}), planRequest(), true)
	if err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	if err := json.Unmarshal(body, &sent); err != nil {
		t.Fatal(err)
	}
	for _, kept := range []string{"tools", "max_output_tokens", "temperature", "tool_choice", "parallel_tool_calls"} {
		if _, ok := sent[kept]; !ok {
			t.Errorf("the request lost %s", kept)
		}
	}
}
