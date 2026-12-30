package wiretest_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models/wiretest"
)

// A tool loop that reasons takes its next request only with the thinking block
// as the provider sent it.
func TestAnthropicThinkingMustBeReplayedAsReceived(t *testing.T) {
	srv := httptest.NewServer(wiretest.New())
	defer srv.Close()
	tool := echoTools(wiretest.APIAnthropic)
	first := post(t, srv, "/v1/messages", nil, apis[0].body("use-tool [quirk:reasoning]", map[string]any{"tools": tool}))
	var thinking, signature, id, args string
	for _, e := range events(first.body) {
		var raw map[string]any
		_ = json.Unmarshal([]byte(e), &raw)
		if d, ok := raw["delta"].(map[string]any); ok {
			switch d["type"] {
			case "thinking_delta":
				thinking += field[string](t, d, "thinking")
			case "signature_delta":
				signature = field[string](t, d, "signature")
			case "input_json_delta":
				args += field[string](t, d, "partial_json")
			}
		}
		if cb, ok := raw["content_block"].(map[string]any); ok && cb["type"] == "tool_use" {
			id = field[string](t, cb, "id")
		}
	}
	if thinking == "" || signature == "" || id == "" || args != `{"value":"from-tool"}` {
		t.Fatalf("stream: %q %q %q %q\n%s", thinking, signature, id, args, first.body)
	}
	// loop is the messages of the next request, with blocks as the assistant's.
	loop := func(blocks []any) []any {
		return []any{
			user("use-tool [quirk:reasoning]"),
			map[string]any{"role": "assistant", "content": blocks},
			anthropicResult(id, "from-tool"),
		}
	}
	next := func(blocks []any) reply {
		extra := map[string]any{"tools": tool, "messages": loop(blocks)}
		return post(t, srv, "/v1/messages", nil, apis[0].body("use-tool [quirk:reasoning]", extra))
	}
	use := map[string]any{"type": "tool_use", "id": id, "name": "echo", "input": map[string]any{"value": "from-tool"}}
	block := map[string]any{"type": "thinking", "thinking": thinking, "signature": signature}
	if r := next([]any{block, use}); r.status != 200 || answerText(r.body) != "tool said: from-tool" {
		t.Fatalf("replayed: %d %s", r.status, r.body)
	}
	if r := next([]any{use}); r.status != 400 || !strings.Contains(r.body, "Expected `thinking` or `redacted_thinking`, but found `tool_use`") {
		t.Fatalf("dropped: %d %s", r.status, r.body)
	}
	edited := map[string]any{"type": "thinking", "thinking": thinking + "!", "signature": signature}
	if r := next([]any{edited, use}); r.status != 400 || !strings.Contains(r.body, "cannot be modified") {
		t.Fatalf("edited: %d %s", r.status, r.body)
	}
	forged := map[string]any{"type": "thinking", "thinking": thinking, "signature": "AAAA"}
	if r := next([]any{forged, use}); r.status != 400 || !strings.Contains(r.body, "Invalid `signature`") {
		t.Fatalf("forged: %d %s", r.status, r.body)
	}
	// A thinking block bound to another prefix: refused, unless the request
	// asks to drop it (and sends the beta header).
	changed := apis[0].body("use-tool [quirk:reasoning]",
		map[string]any{"tools": tool, "system": "a different system prompt", "messages": loop([]any{block, use})})
	if r := post(t, srv, "/v1/messages", nil, changed); r.status != 400 || !strings.Contains(r.body, "bound to a different conversation") {
		t.Fatalf("rebound: %d %s", r.status, r.body)
	}
	changed["thinking"] = map[string]any{"type": "adaptive", "block_binding": map[string]any{"prefix_mismatch_behavior": "drop_block"}}
	if r := post(t, srv, "/v1/messages", nil, changed); r.status != 400 || !strings.Contains(r.body, "block_binding: Extra inputs are not permitted") {
		t.Fatalf("no beta header: %d %s", r.status, r.body)
	}
	if r := post(t, srv, "/v1/messages", map[string]string{"anthropic-beta": "thinking-binding-controls-2026-08-01"}, changed); r.status != 200 {
		t.Fatalf("drop_block: %d %s", r.status, r.body)
	}
}

func TestResponsesReasoningItemsMustBeReplayed(t *testing.T) {
	srv := httptest.NewServer(wiretest.New())
	defer srv.Close()
	tool := echoTools(wiretest.APIResponses)
	body := apis[1].body("use-tool [quirk:reasoning]", map[string]any{"tools": tool, "include": []string{"reasoning.encrypted_content"}})
	first := post(t, srv, "/v1/responses", nil, body)
	var reasoning, call map[string]any
	for _, e := range events(first.body) {
		var raw struct {
			Type string         `json:"type"`
			Item map[string]any `json:"item"`
		}
		_ = json.Unmarshal([]byte(e), &raw)
		if raw.Type == "response.output_item.done" {
			switch raw.Item["type"] {
			case "reasoning":
				reasoning = raw.Item
			case "function_call":
				call = raw.Item
			}
		}
	}
	if reasoning == nil || call == nil || reasoning["encrypted_content"] == nil {
		t.Fatalf("stream: %s", first.body)
	}
	next := func(items ...any) reply {
		input := append([]any{user("use-tool [quirk:reasoning]")}, items...)
		input = append(input, map[string]any{"type": "function_call_output", "call_id": call["call_id"], "output": "from-tool"})
		return post(t, srv, "/v1/responses", nil, apis[1].body("x", map[string]any{"tools": tool, "input": input}))
	}
	if r := next(reasoning, call); r.status != 200 || answerText(r.body) != "tool said: from-tool" {
		t.Fatalf("replayed: %d %s", r.status, r.body)
	}
	if r := next(call); r.status != 400 || !strings.Contains(r.body, "of type 'function_call' was provided without its required 'reasoning' item") {
		t.Fatalf("dropped: %d %s", r.status, r.body)
	}
	orphaned := []any{user("use-tool [quirk:reasoning]"), reasoning, user("next [quirk:reasoning]")}
	alone := post(t, srv, "/v1/responses", nil, apis[1].body("x", map[string]any{"input": orphaned}))
	if alone.status != 400 || !strings.Contains(alone.body, "of type 'reasoning' was provided without its required following item") {
		t.Fatalf("reasoning alone: %d %s", alone.status, alone.body)
	}
	forged := map[string]any{"id": reasoning["id"], "type": "reasoning", "summary": []any{}, "encrypted_content": "nope"}
	if r := next(forged, call); r.status != 400 || !strings.Contains(r.body, "could not be verified") {
		t.Fatalf("forged: %d %s", r.status, r.body)
	}
	// Without the include the reasoning item carries no encrypted content.
	plain := post(t, srv, "/v1/responses", nil, apis[1].body("use-tool [quirk:reasoning]", map[string]any{"tools": tool}))
	if strings.Contains(plain.body, "encrypted_content") {
		t.Fatalf("encrypted content without include: %s", plain.body)
	}
}

func TestChatReasoningContentMustBePassedBackInTheToolLoop(t *testing.T) {
	srv := httptest.NewServer(wiretest.New())
	defer srv.Close()
	tool := echoTools(wiretest.APIChat)
	first := post(t, srv, "/v1/chat/completions", nil, apis[2].body("use-tool [quirk:reasoning]", map[string]any{"tools": tool}))
	if !strings.Contains(first.body, "reasoning_content") {
		t.Fatalf("no reasoning: %s", first.body)
	}
	next := func(reasoning string) reply {
		toolCall := map[string]any{"id": "c1", "type": "function", "function": map[string]any{"name": "echo", "arguments": "{}"}}
		assistant := map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{toolCall}}
		if reasoning != "" {
			assistant["reasoning_content"] = reasoning
		}
		result := map[string]any{"role": "tool", "tool_call_id": "c1", "content": "from-tool"}
		extra := map[string]any{"tools": tool, "messages": []any{user("use-tool [quirk:reasoning]"), assistant, result}}
		return post(t, srv, "/v1/chat/completions", nil, apis[2].body("x", extra))
	}
	if r := next("thinking about: use-tool"); r.status != 200 {
		t.Fatalf("replayed: %d %s", r.status, r.body)
	}
	if r := next(""); r.status != 400 || !strings.Contains(r.body, "`reasoning_content` in the thinking mode must be passed back to the API.") {
		t.Fatalf("dropped: %d %s", r.status, r.body)
	}
}

func TestGeminiThoughtSignaturesMustBeReplayedInTheToolLoop(t *testing.T) {
	srv := httptest.NewServer(wiretest.New())
	defer srv.Close()
	tool := echoTools(wiretest.APIGemini)
	first := post(t, srv, apis[3].path, nil, apis[3].body("use-tool [quirk:reasoning]", map[string]any{"tools": tool}))
	var thoughtPart, callPart map[string]any
	for _, e := range events(first.body) {
		var raw struct {
			Candidates []struct {
				Content struct {
					Parts []map[string]any `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
		}
		_ = json.Unmarshal([]byte(e), &raw)
		for _, cand := range raw.Candidates {
			for _, p := range cand.Content.Parts {
				if isThought, _ := p["thought"].(bool); isThought && p["thoughtSignature"] != nil {
					thoughtPart = p
				}
				if p["functionCall"] != nil {
					callPart = p
				}
			}
		}
	}
	if thoughtPart == nil || callPart == nil || callPart["thoughtSignature"] == nil {
		t.Fatalf("stream: %s", first.body)
	}
	call, ok := callPart["functionCall"].(map[string]any)
	if !ok {
		t.Fatalf("the call is %v", callPart["functionCall"])
	}
	next := func(parts ...any) reply {
		response := map[string]any{"id": call["id"], "name": "echo", "response": map[string]any{"output": "from-tool"}}
		return post(t, srv, apis[3].path, nil, apis[3].body("x", map[string]any{
			"tools": tool,
			"contents": []any{
				map[string]any{"role": "user", "parts": []any{map[string]any{"text": "use-tool [quirk:reasoning]"}}},
				map[string]any{"role": "model", "parts": parts},
				map[string]any{"role": "user", "parts": []any{map[string]any{"functionResponse": response}}},
			},
		}))
	}
	if r := next(thoughtPart, callPart); r.status != 200 || answerText(r.body) != "tool said: from-tool" {
		t.Fatalf("replayed: %d %s", r.status, r.body)
	}
	if r := next(callPart); r.status != 400 || !strings.Contains(r.body, "missing its required thought part") {
		t.Fatalf("dropped thought: %d %s", r.status, r.body)
	}
}
