package wire

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

var gptTestModel = models.ModelConfig{Name: "gpt-test", Facts: models.ModelFacts{Window: models.WindowTokens(200_000)}}

func TestResponsesStreamNormalizesTextReasoningAndUsage(t *testing.T) {
	token := testToken()
	var request struct {
		Model        string            `json:"model"`
		Store        bool              `json:"store"`
		Stream       bool              `json:"stream"`
		Instructions string            `json:"instructions"`
		Input        []json.RawMessage `json:"input"`
		Include      []string          `json:"include"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+token {
			t.Errorf("authorization = %q", got)
		}
		for _, header := range []string{"chatgpt-account-id", "originator", "OpenAI-Beta"} {
			if got := r.Header.Get(header); got != "" {
				t.Errorf("%s must not be sent: %q", header, got)
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		writeSSE(t, w, `{"type":"response.output_item.added","output_index":0,"item":{"type":"reasoning","id":"rs_1"}}`)
		writeSSE(t, w, `{"type":"response.reasoning_summary_text.delta","output_index":0,"delta":"thinking"}`)
		writeSSE(t, w, `{"type":"response.output_item.done","output_index":0,"item":{"type":"reasoning","id":"rs_1",`+
			`"summary":[{"type":"summary_text","text":"thinking"}],"encrypted_content":"opaque"}}`)
		writeSSE(t, w, `{"type":"response.output_item.added","output_index":1,"item":{"type":"message","role":"assistant"}}`)
		writeSSE(t, w, `{"type":"response.output_text.delta","output_index":1,"delta":"hello"}`)
		writeSSE(t, w, `{"type":"response.output_item.done","output_index":1,"item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello"}]}}`)
		writeSSE(t, w, `{"type":"response.completed","response":{"id":"resp_1","status":"completed",`+
			`"usage":{"input_tokens":2,"output_tokens":3,"total_tokens":5,"input_tokens_details":{"cached_tokens":1}}}}`)
	}))
	defer server.Close()

	client, err := New(Responses{}, Connection{Endpoint: server.URL, APIKey: token}, gptTestModel)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := client.Stream(context.Background(), models.ModelRequest{
		SystemInstructions: "system",
		Messages:           []models.Message{models.UserMessage("hi")},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()

	var events []models.ModelEvent
	for {
		event, recvErr := stream.Recv(context.Background())
		if recvErr != nil {
			break
		}
		events = append(events, event)
	}
	if len(events) != 5 {
		t.Fatalf("events = %+v", events)
	}
	if events[0].Kind != models.ModelEventKindReasoningDelta || events[0].Text != "thinking" {
		t.Fatalf("reasoning event = %+v", events[0])
	}
	if events[1].Kind != models.ModelEventKindReasoningDone || len(events[1].ReasoningArtifact) == 0 {
		t.Fatalf("reasoning done event = %+v", events[1])
	}
	if events[2].Kind != models.ModelEventKindTextDelta || events[2].Text != "hello" {
		t.Fatalf("text event = %+v", events[2])
	}
	if events[3].Kind != models.ModelEventKindUsage || events[3].Usage.TotalTokens != 5 || events[3].Usage.CacheReadTokens != 1 {
		t.Fatalf("usage event = %+v", events[3])
	}
	if events[4].Usage != events[3].Usage {
		t.Fatalf("Done carries %+v, want the Usage event's %+v, as the other wires do", events[4].Usage, events[3].Usage)
	}
	if events[4].Kind != models.ModelEventKindDone || events[4].StopReason != models.StopReasonEndTurn {
		t.Fatalf("done event = %+v", events[4])
	}
	if request.Model != "gpt-test" || request.Store || !request.Stream || request.Instructions != "system" {
		t.Fatalf("request = %+v", request)
	}
	if len(request.Input) != 1 || len(request.Include) != 1 || request.Include[0] != "reasoning.encrypted_content" {
		t.Fatalf("input/include = %+v / %+v", request.Input, request.Include)
	}
}

func TestResponsesReplaysReasoningArtifact(t *testing.T) {
	artifact := []byte(`{"type":"reasoning","id":"rs_1","encrypted_content":"opaque"}`)
	reasoned := models.Message{Role: models.RoleAssistant, Parts: []models.ContentPart{{Kind: models.ContentKindReasoning, Signature: artifact}}}
	body, _, err := encodeResponsesRequest(gptTestModel, models.ModelRequest{Messages: []models.Message{reasoned, models.UserMessage("next")}})
	if err != nil {
		t.Fatal(err)
	}
	var request struct {
		Input []json.RawMessage `json:"input"`
	}
	if err := json.Unmarshal(body, &request); err != nil {
		t.Fatal(err)
	}
	if len(request.Input) != 2 || string(request.Input[0]) != string(artifact) {
		t.Fatalf("input = %s", request.Input)
	}
}

// The provider's item ID goes back as the function_call's id, and the call
// ID as its call_id and the output's call_id. A Session saved before
// ToolCall.Signature packed the item ID into the call ID, and still replays.
func TestResponsesReplaysToolCallItemID(t *testing.T) {
	for _, tc := range []struct {
		name string
		call models.ToolCall
	}{
		{name: "signature", call: models.ToolCall{ID: "call_1", Signature: []byte("fc_1")}},
		{name: "packed call ID", call: models.ToolCall{ID: "call_1|fc_1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.call.ToolID = "demo.echo"
			tc.call.Arguments = []byte(`{"value":"x"}`)
			result := models.ToolResult{CallID: tc.call.ID, Status: models.ToolResultStatusOK, Content: []models.ContentPart{{Kind: models.ContentKindText, Text: "done"}}}
			body, _, err := encodeResponsesRequest(gptTestModel, models.ModelRequest{Messages: []models.Message{
				models.UserMessage("go"),
				{Role: models.RoleAssistant, ToolCalls: []models.ToolCall{tc.call}},
				{Role: models.RoleToolResult, ToolResult: &result},
			}})
			if err != nil {
				t.Fatal(err)
			}
			var request struct {
				Input []map[string]any `json:"input"`
			}
			if err := json.Unmarshal(body, &request); err != nil {
				t.Fatal(err)
			}
			if len(request.Input) != 3 {
				t.Fatalf("input = %v", request.Input)
			}
			call, output := request.Input[1], request.Input[2]
			if call["type"] != "function_call" || call["id"] != "fc_1" || call["call_id"] != "call_1" {
				t.Fatalf("function_call = %v", call)
			}
			if output["type"] != "function_call_output" || output["call_id"] != "call_1" {
				t.Fatalf("function_call_output = %v", output)
			}
		})
	}
}

func TestResponsesStreamReassemblesToolCall(t *testing.T) {
	token := testToken()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		name := providerFunctionName("demo.echo")
		writeSSE(t, w, `{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"`+name+`"}}`)
		writeSSE(t, w, `{"type":"response.function_call_arguments.delta","output_index":0,"delta":"{\"value\":"}`)
		writeSSE(t, w, `{"type":"response.function_call_arguments.delta","output_index":0,"delta":"\"x\"}"}`)
		writeSSE(t, w, `{"type":"response.output_item.done","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"`+name+`","arguments":"{\"value\":\"x\"}"}}`)
		writeSSE(t, w, `{"type":"response.completed","response":{"status":"completed"}}`)
	}))
	defer server.Close()

	client, err := New(Responses{}, Connection{Endpoint: server.URL, APIKey: token}, gptTestModel)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := client.Stream(context.Background(), models.ModelRequest{Tools: []models.ToolSpec{{ID: "demo.echo", InputSchema: []byte(`{"type":"object"}`)}}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()

	wantOpened(t, stream, "demo.echo")
	toolEvent, err := stream.Recv(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if toolEvent.Kind != models.ModelEventKindToolCall || toolEvent.ToolCall == nil {
		t.Fatalf("tool event = %+v", toolEvent)
	}
	if toolEvent.ToolCall.ID != "call_1" || string(toolEvent.ToolCall.Signature) != "fc_1" || toolEvent.ToolCall.ToolID != "demo.echo" || string(toolEvent.ToolCall.Arguments) != `{"value":"x"}` {
		t.Fatalf("tool call = %+v", toolEvent.ToolCall)
	}
	doneEvent, err := stream.Recv(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if doneEvent.Kind != models.ModelEventKindDone || doneEvent.StopReason != models.StopReasonToolCalls {
		t.Fatalf("done event = %+v", doneEvent)
	}
}

func TestResponsesCallWithoutCallIDFailsTheStream(t *testing.T) {
	token := testToken()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		// A function_call item with a name but no call_id can never be
		// delivered. The Turn must not end as a final answer: the model asked
		// for a tool, so the stream fails.
		writeSSE(t, w, `{"type":"response.output_item.done","output_index":0,"item":{"type":"function_call","id":"fc_1","name":"`+providerFunctionName("demo.echo")+`","arguments":"{}"}}`)
		writeSSE(t, w, `{"type":"response.completed","response":{"status":"completed"}}`)
	}))
	defer server.Close()

	client, err := New(Responses{}, Connection{Endpoint: server.URL, APIKey: token}, gptTestModel)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := client.Stream(context.Background(), models.ModelRequest{Tools: []models.ToolSpec{{ID: "demo.echo", InputSchema: []byte(`{"type":"object"}`)}}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()

	if event, err := stream.Recv(context.Background()); !models.IsCode(err, models.CodeModelProtocolFailure) {
		t.Fatalf("event = %+v, err = %v, want model_protocol_failure", event, err)
	}
}

// A response that the output limit cut off delivers the calls that finished
// and drops the one cut short: its arguments are incomplete. The stop stays
// StopReasonMaxTokens, so the agent learns that the reply was cut off.
func TestResponsesCutOffDropsTheUnfinishedCallAndReportsMaxTokens(t *testing.T) {
	name := providerFunctionName("demo.echo")
	calls, stop := responsesCallsAndStop(t,
		`{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"`+name+`"}}`,
		`{"type":"response.output_item.done","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"`+name+`","arguments":"{\"value\":\"x\"}"}}`,
		`{"type":"response.output_item.added","output_index":1,"item":{"type":"function_call","id":"fc_2","call_id":"call_2","name":"`+name+`"}}`,
		`{"type":"response.function_call_arguments.delta","output_index":1,"delta":"{\"value\":\"a long"}`,
		`{"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}}`)
	if stop != models.StopReasonMaxTokens {
		t.Fatalf("stop reason = %q, want %q", stop, models.StopReasonMaxTokens)
	}
	if len(calls) != 1 || calls[0].ID != "call_1" || string(calls[0].Arguments) != `{"value":"x"}` {
		t.Fatalf("calls = %+v, want only the finished call", calls)
	}
}

// A call whose arguments finished before the cut-off is delivered, even
// without its output_item.done.
func TestResponsesCutOffDeliversACallWhoseArgumentsFinished(t *testing.T) {
	name := providerFunctionName("demo.echo")
	calls, stop := responsesCallsAndStop(t,
		`{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"`+name+`"}}`,
		`{"type":"response.function_call_arguments.done","output_index":0,"arguments":"{\"value\":\"x\"}"}`,
		`{"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}}`)
	if stop != models.StopReasonMaxTokens || len(calls) != 1 || string(calls[0].Arguments) != `{"value":"x"}` {
		t.Fatalf("calls %+v, stop %q; want the finished call and %q", calls, stop, models.StopReasonMaxTokens)
	}
}

// responsesCallsAndStop streams the given SSE events through a Responses
// client and returns the Tool calls and the stop reason it reports.
func responsesCallsAndStop(t *testing.T, events ...string) ([]models.ToolCall, models.StopReason) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range events {
			writeSSE(t, w, e)
		}
	}))
	defer server.Close()
	client, err := New(Responses{}, Connection{Endpoint: server.URL, APIKey: testToken()}, gptTestModel)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := client.Stream(context.Background(), models.ModelRequest{Tools: []models.ToolSpec{{ID: "demo.echo", InputSchema: []byte(`{"type":"object"}`)}}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	var calls []models.ToolCall
	for {
		event, err := stream.Recv(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		switch event.Kind {
		case models.ModelEventKindToolCall:
			calls = append(calls, *event.ToolCall)
		case models.ModelEventKindDone:
			return calls, event.StopReason
		}
	}
}

// testToken is an unsigned token shaped like a ChatGPT sign-in's, with an
// account ID in its claims.
func testToken() string {
	encode := func(value string) string {
		return base64.RawURLEncoding.EncodeToString([]byte(value))
	}
	payload, _ := json.Marshal(map[string]any{
		"https://api.openai.com/auth": map[string]string{"chatgpt_account_id": "account-test"},
	})
	return encode(`{"alg":"none"}`) + "." + encode(string(payload)) + ".signature"
}

// Sessions saved before deltas were coalesced hold a reply as one text Part
// per fragment; replaying them must still send one output message per
// block, not one per fragment.
func TestConvertResponsesMessageJoinsAdjacentText(t *testing.T) {
	message := models.Message{Role: models.RoleAssistant, Parts: []models.ContentPart{
		{Kind: models.ContentKindText, Text: "hel"}, {Kind: models.ContentKindText, Text: "lo"}, {Kind: models.ContentKindText, Text: " world"},
	}}
	items, err := convertResponsesMessage(message, map[string]string{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %#v", items)
	}
	out, ok := items[0].(responsesOutputMessage)
	if !ok || len(out.Content) != 1 {
		t.Fatalf("item = %#v", items[0])
	}
	if content, ok := out.Content[0].(map[string]any); !ok || content["text"] != "hello world" {
		t.Fatalf("content = %#v", out.Content[0])
	}
}

func TestConvertResponsesMessageToolResultKeepsJSONContent(t *testing.T) {
	message := models.Message{
		Role:       models.RoleToolResult,
		ToolResult: &models.ToolResult{CallID: "c1", Status: models.ToolResultStatusOK},
		Parts:      []models.ContentPart{{Kind: models.ContentKindJSON, Text: `{"summary":"sunny"}`}},
	}
	items, err := convertResponsesMessage(message, map[string]string{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %#v", items)
	}
	output, ok := items[0].(responsesFunctionOutput)
	if !ok || output.Output != `{"summary":"sunny"}` {
		t.Fatalf("output = %#v", items[0])
	}
}

func TestConvertResponsesMessageToolResultFallsBackToSafeError(t *testing.T) {
	message := models.Message{
		Role:       models.RoleToolResult,
		ToolResult: &models.ToolResult{CallID: "c1", Status: models.ToolResultStatusFailed, SafeError: "upstream is down"},
	}
	items, err := convertResponsesMessage(message, map[string]string{}, true)
	if err != nil {
		t.Fatal(err)
	}
	output, ok := items[0].(responsesFunctionOutput)
	if !ok || output.Output != "upstream is down" {
		t.Fatalf("output = %#v", items[0])
	}
}
