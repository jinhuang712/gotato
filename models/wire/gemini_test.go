package wire

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

func TestGeminiEncodesSystemToolsContentsAndGenConfig(t *testing.T) {
	temp := 0.25
	request := models.ModelRequest{
		SystemInstructions: "be concise",
		Tools: []models.ToolSpec{{
			ID:          "demo.echo",
			Description: "Echo input",
			InputSchema: []byte(`{"type":"object","properties":{"q":{"type":"string"}}}`),
		}},
		Messages: []models.Message{
			{Role: models.RoleUser, Parts: []models.ContentPart{
				{Kind: models.ContentKindText, Text: "see"},
				testImage,
			}},
		},
		Sampling: models.Sampling{Temperature: &temp, MaxTokens: 1024, ReasoningEffort: "medium"},
	}
	encoded, err := Gemini{}.Encode(Call{Model: modelOf(models.ModelFacts{}), Request: request, APIKey: "gkey"})
	if err != nil {
		t.Fatal(err)
	}
	if got := encoded.Header.Get("x-goog-api-key"); got != "gkey" {
		t.Fatalf("x-goog-api-key = %q", got)
	}
	body := topLevel(t, string(encoded.Body))
	for _, key := range []string{"systemInstruction", "tools", "contents", "generationConfig"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("missing %s in %s", key, encoded.Body)
		}
	}
	if !strings.Contains(string(body["tools"]), `"parametersJsonSchema"`) || !strings.Contains(string(body["tools"]), `"demo_echo"`) {
		t.Fatalf("tools = %s", body["tools"])
	}
	if !strings.Contains(string(body["generationConfig"]), `"thinkingLevel":"MEDIUM"`) || !strings.Contains(string(body["generationConfig"]), `"includeThoughts":true`) {
		t.Fatalf("generationConfig = %s", body["generationConfig"])
	}
}

func TestGeminiRefusesReasoningSummary(t *testing.T) {
	_, err := Gemini{}.Encode(Call{
		Model:   modelOf(models.ModelFacts{}),
		Request: models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}, Sampling: models.Sampling{ReasoningSummary: "auto"}},
	})
	if !models.IsCode(err, models.CodeNotSupported) {
		t.Fatalf("err = %v, want not_supported", err)
	}
}

func TestGeminiMergesParallelToolResultsAndHandlesSyntheticIDs(t *testing.T) {
	request := models.ModelRequest{
		Tools: []models.ToolSpec{{ID: "echo"}},
		Messages: []models.Message{
			models.UserMessage("run two"),
			{
				Role: models.RoleAssistant,
				ToolCalls: []models.ToolCall{
					{ID: "gemini_call_1", ToolID: "echo", Arguments: []byte(`{"q":"1"}`), Signature: []byte(`{"google":{"thought_signature":"sig-1"}}`)},
					{ID: "real_2", ToolID: "echo", Arguments: []byte(`{"q":"2"}`)},
				},
			},
			textResult("gemini_call_1", "ok1"),
			{Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: "real_2", Status: models.ToolResultStatusFailed, SafeError: "boom"}, Parts: []models.ContentPart{}},
		},
	}
	raw, _, err := encodeGeminiRequest(modelOf(models.ModelFacts{}), request)
	if err != nil {
		t.Fatal(err)
	}
	var parsed geminiRequest
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Contents) != 3 {
		t.Fatalf("contents = %d, want 3 merged turns: %s", len(parsed.Contents), raw)
	}
	modelParts := parsed.Contents[1].Parts
	if modelParts[0].FunctionCall.ID != "" || modelParts[0].ThoughtSignature != "sig-1" || modelParts[1].FunctionCall.ID != "real_2" {
		t.Fatalf("modelParts = %+v", modelParts)
	}
	userParts := parsed.Contents[2].Parts
	if len(userParts) != 2 ||
		userParts[0].FunctionResponse.ID != "" || userParts[0].FunctionResponse.Name != "echo" ||
		userParts[1].FunctionResponse.ID != "real_2" || userParts[1].FunctionResponse.Response["error"] != "boom" {
		t.Fatalf("userParts = %+v", userParts)
	}
}

// A Session finds a Tool Result by the ID of its call, so an ID this wire makes
// up is not used again by a later reply.
func TestGeminiMakesUpAnIDNoOtherReplyHas(t *testing.T) {
	seen := map[models.ToolCallID]bool{}
	for range 2 {
		events, _, err := decodeAll(t, newDecoderFor(APIGemini), []string{
			`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"a"}},{"functionCall":{"name":"b"}}]},"finishReason":"STOP"}]}`,
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if event.Kind == models.ModelEventKindToolCall {
				seen[event.ToolCall.ID] = true
			}
		}
	}
	if len(seen) != 4 {
		t.Fatalf("IDs = %v, want 4 different ones", seen)
	}
}

func TestGeminiDecodesThoughtsSignaturesCallsAndUsage(t *testing.T) {
	frames := []string{
		`{"candidates":[{"content":{"role":"model","parts":[{"thought":true,"text":"plan "} ]}}],"modelVersion":"gemini-3.5-flash"}`,
		`{"candidates":[{"content":{"role":"model","parts":[{"thought":true,"text":"more","thoughtSignature":"tsig-1"}]}}]}`,
		`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"demo_echo","args":{"q":"hi"}},"thoughtSignature":"csig-1"}]},` +
			`"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":100,"cachedContentTokenCount":40,` +
			`"candidatesTokenCount":10,"thoughtsTokenCount":20,"totalTokenCount":130}}`,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeReply(t, w, frames)
	}))
	defer server.Close()
	client := newClientFor(t, Gemini{}, server.URL, modelOf(models.ModelFacts{}))
	stream, err := client.Stream(context.Background(), models.ModelRequest{
		Tools:    []models.ToolSpec{{ID: "demo.echo"}},
		Messages: []models.Message{models.UserMessage("hi")},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	reply := models.NewReplyBuilder(models.Message{}, 0)
	for !reply.Done() {
		ev, err := stream.Recv(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if err := reply.Add(ev); err != nil {
			t.Fatal(err)
		}
	}
	msg := reply.Message()
	if msg.StopReason != models.StopReasonToolCalls || msg.Model != "gemini-3.5-flash" {
		t.Fatalf("stop=%q model=%q", msg.StopReason, msg.Model)
	}
	if msg.Usage.InputTokens != 100 || msg.Usage.CacheReadTokens != 40 || msg.Usage.OutputTokens != 30 || msg.Usage.TotalTokens != 130 {
		t.Fatalf("usage = %+v", msg.Usage)
	}
	if len(msg.ToolCalls) != 1 || !strings.HasPrefix(string(msg.ToolCalls[0].ID), geminiSyntheticCallIDPrefix) || msg.ToolCalls[0].ToolID != "demo.echo" {
		t.Fatalf("calls = %+v", msg.ToolCalls)
	}
	// Replay message in Round 1 and start Round 2 with RoundReasoning=true.
	msg.Parts = append(msg.Parts, models.ContentPart{Kind: models.ContentKindText, Text: "calling"})
	req := models.ModelRequest{
		Tools: []models.ToolSpec{{ID: "demo.echo"}},
		Messages: []models.Message{
			models.UserMessage("hi"),
			msg,
			textResult(msg.ToolCalls[0].ID, "done"),
			models.UserMessage("next"),
		},
	}
	kept, _, err := encodeGeminiRequest(modelOf(models.ModelFacts{RoundReasoning: false}), req)
	if err != nil || !strings.Contains(string(kept), "tsig-1") || !strings.Contains(string(kept), "csig-1") {
		t.Fatalf("roundReasoning=false: err=%v body=%s", err, kept)
	}
	dropped, _, err := encodeGeminiRequest(modelOf(models.ModelFacts{RoundReasoning: true}), req)
	if err != nil || strings.Contains(string(dropped), "tsig-1") || !strings.Contains(string(dropped), "csig-1") {
		t.Fatalf("roundReasoning=true: err=%v body=%s", err, dropped)
	}
}

func TestGeminiStopReasonsAndPromptBlock(t *testing.T) {
	for _, tc := range []struct {
		reason string
		want   models.StopReason
	}{
		{"STOP", models.StopReasonEndTurn},
		{"MAX_TOKENS", models.StopReasonMaxTokens},
		{"SAFETY", models.StopReasonError},
		{"MALFORMED_FUNCTION_CALL", models.StopReasonError},
		{"TOO_MANY_TOOL_CALLS", models.StopReasonError},
		{"MISSING_THOUGHT_SIGNATURE", models.StopReasonError},
		{"IMAGE_PROHIBITED_CONTENT", models.StopReasonError},
		{"NO_IMAGE", models.StopReasonError},
		{"OTHER", models.StopReasonError},
	} {
		dec := newGeminiDecoder(toolNames{})
		events, done, err := decodeAll(t, dec, []string{
			`{"candidates":[{"content":{"role":"model","parts":[{"text":"hi"}]},"finishReason":"` + tc.reason + `"}]}`,
		})
		if err != nil || !done || events[len(events)-1].StopReason != tc.want {
			t.Errorf("%s: done=%v err=%v events=%+v", tc.reason, done, err, events)
		}
	}
	dec := newGeminiDecoder(toolNames{})
	_, _, err := dec.Decode(SSEEvent{Data: `{"promptFeedback":{"blockReason":"SAFETY","blockReasonMessage":"unsafe content"}}`})
	if err == nil || !strings.Contains(err.Error(), "SAFETY") || !strings.Contains(err.Error(), "unsafe content") {
		t.Fatalf("blockReason err = %v", err)
	}
}

func TestGeminiUnsignedParallelCallsAndNullArgs(t *testing.T) {
	raw, _, err := encodeGeminiRequest(modelOf(models.ModelFacts{}), models.ModelRequest{
		Tools: []models.ToolSpec{{ID: "echo"}},
		Messages: []models.Message{
			models.UserMessage("two"),
			{
				Role: models.RoleAssistant,
				ToolCalls: []models.ToolCall{
					{ID: "c1", ToolID: "echo", Arguments: []byte(`{"q":"1"}`)},
					{ID: "c2", ToolID: "echo", Arguments: []byte(`{"q":"2"}`)},
				},
			},
			textResult("c1", "a"),
			textResult("c2", "b"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var parsed geminiRequest
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	parts := parsed.Contents[1].Parts
	if len(parts) != 2 || parts[0].ThoughtSignature != geminiSkipThoughtSignature || parts[1].ThoughtSignature != "" {
		t.Fatalf("unsigned parallel calls = %+v, want skip validator on first call only", parts)
	}

	dec := newGeminiDecoder(toolNames{})
	events, done, err := decodeAll(t, dec, []string{
		`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"echo","args":null}}]},"finishReason":"STOP"}]}`,
	})
	if err != nil || !done {
		t.Fatalf("decode null args: done=%v err=%v", done, err)
	}
	var callArgs []byte
	for _, ev := range events {
		if ev.Kind == models.ModelEventKindToolCall {
			callArgs = ev.ToolCall.Arguments
		}
	}
	if string(callArgs) != "{}" {
		t.Fatalf("decoded args = %q, want {}", callArgs)
	}
}
