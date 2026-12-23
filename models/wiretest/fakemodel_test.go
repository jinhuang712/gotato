package wiretest_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models/wiretest"
)

func TestPlainReplyOnEachWireAPI(t *testing.T) {
	finals := map[string][]string{
		wiretest.APIAnthropic: {"message_stop", "text_delta", `"stop_reason":"end_turn"`},
		wiretest.APIResponses: {"response.completed", "response.output_text.delta", `"cached_tokens":0`},
		wiretest.APIChat:      {"[DONE]", `"finish_reason":"stop"`, `"prompt_tokens"`},
		wiretest.APIGemini:    {`"finishReason":"STOP"`, `"promptTokenCount"`, `"fake:"`},
	}
	for _, api := range apis {
		t.Run(api.name, func(t *testing.T) {
			srv := httptest.NewServer(wiretest.New())
			defer srv.Close()
			r := post(t, srv, api.path, nil, api.body("hello there", nil))
			if r.status != 200 || r.err != nil {
				t.Fatalf("%d %v %s", r.status, r.err, r.body)
			}
			for _, want := range finals[api.name] {
				if !strings.Contains(r.body, want) {
					t.Errorf("stream lacks %s:\n%s", want, r.body)
				}
			}
			if joined := strings.ReplaceAll(r.body, `","`, ""); !strings.Contains(r.body, "fake") {
				t.Errorf("no echo in %s", joined)
			}
		})
	}
}

func TestCachedTokensInEachProvidersField(t *testing.T) {
	want := map[string]string{
		wiretest.APIAnthropic: `"cache_read_input_tokens":1200`,
		wiretest.APIResponses: `"input_tokens_details":{"cached_tokens":1200}`,
		wiretest.APIChat:      `"prompt_tokens_details":{"audio_tokens":0,"cached_tokens":1200}`,
		wiretest.APIGemini:    `"cachedContentTokenCount":1200`,
	}
	for _, api := range apis {
		srv := httptest.NewServer(wiretest.New())
		r := post(t, srv, api.path, nil, api.body(strings.Repeat("filler text ", 400)+"[quirk:cached=1200]", nil))
		srv.Close()
		if !strings.Contains(r.body, want[api.name]) {
			t.Errorf("%s: %s", api.name, r.body)
		}
	}
}

func TestChatSendsNoUsageUnlessAsked(t *testing.T) {
	srv := httptest.NewServer(wiretest.New())
	defer srv.Close()
	r := post(t, srv, "/v1/chat/completions", nil, map[string]any{"model": "m", "stream": true, "messages": []any{user("hi")}})
	if strings.Contains(r.body, "prompt_tokens") {
		t.Fatalf("usage without include_usage: %s", r.body)
	}
}

func TestRequestsAreRecorded(t *testing.T) {
	g := wiretest.New()
	srv := httptest.NewServer(g)
	defer srv.Close()
	post(t, srv, "/v1/responses", map[string]string{"session-id": "s1"}, apis[1].body("record me", map[string]any{"prompt_cache_key": "k1"}))
	got := g.Requests()
	if len(got) != 1 {
		t.Fatalf("%d requests", len(got))
	}
	r := got[0]
	if r.API != wiretest.APIResponses || r.Method != http.MethodPost || r.Path != "/v1/responses" || r.Header.Get("session-id") != "s1" ||
		r.JSON["prompt_cache_key"] != "k1" || r.UserText != "record me" || r.Status != 200 || r.Outcome != "ok" || len(r.Body) == 0 {
		t.Fatalf("recorded %+v", r)
	}
	g.Reset()
	if len(g.Requests()) != 0 {
		t.Fatal("Reset kept requests")
	}
}

func TestAuthAndMalformedToolLoopsAreRefused(t *testing.T) {
	srv := httptest.NewServer(wiretest.New())
	defer srv.Close()
	for _, api := range apis {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+api.path, strings.NewReader("{}"))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s without key: %d", api.name, resp.StatusCode)
		}
	}
	response := map[string]any{"name": "echo", "response": map[string]any{"output": "x"}}
	orphan := map[string]map[string]any{
		wiretest.APIAnthropic: {"messages": []any{user("q"), anthropicResult("t1", "x")}},
		wiretest.APIResponses: {"input": []any{user("q"), map[string]any{"type": "function_call_output", "call_id": "c1", "output": "x"}}},
		wiretest.APIChat:      {"messages": []any{user("q"), map[string]any{"role": "tool", "tool_call_id": "c1", "content": "x"}}},
		wiretest.APIGemini:    {"contents": []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": "q"}, map[string]any{"functionResponse": response}}}}},
	}
	for _, api := range apis {
		r := post(t, srv, api.path, nil, api.body("q", orphan[api.name]))
		if r.status != 400 {
			t.Errorf("%s orphan result: %d %s", api.name, r.status, r.body)
		}
	}
}

func TestMidConversationSystemMessages(t *testing.T) {
	g := wiretest.New()
	srv := httptest.NewServer(g)
	defer srv.Close()
	system := func(text string) map[string]any { return map[string]any{"role": "system", "content": text} }
	assistant := map[string]any{"role": "assistant", "content": "ok"}
	toolUse := map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": "t1", "name": "x", "input": map[string]any{}}}}
	toolResult := anthropicResult("t1", "r")
	anthropic := func(model string, messages ...any) reply {
		return post(t, srv, "/v1/messages", nil, apis[0].body("x", map[string]any{"model": model, "messages": messages}))
	}
	// After a user turn, last or before an assistant turn: accepted on the models that take it.
	if r := anthropic("claude-sonnet-5-5", user("q"), system("s"), assistant, user("again")); r.status != 200 {
		t.Fatalf("after user: %d %s", r.status, r.body)
	}
	if r := anthropic("claude-opus-5-5-20260101", user("q"), toolUse, toolResult, system("s")); r.status != 200 {
		t.Fatalf("after tool results: %d %s", r.status, r.body)
	}
	if got := g.Requests(); len(got[0].MidSystem) != 1 || got[0].MidSystem[0] != 1 || got[1].MidSystem[0] != 3 {
		t.Fatalf("recorded positions: %+v %+v", got[0].MidSystem, got[1].MidSystem)
	}
	for name, r := range map[string]reply{
		"sonnet 5":               anthropic("claude-sonnet-5", user("q"), system("s"), assistant, user("again")),
		"first entry":            anthropic("claude-sonnet-5-5", system("s"), user("q")),
		"after an assistant":     anthropic("claude-sonnet-5-5", user("q"), assistant, system("s")),
		"between use and result": anthropic("claude-sonnet-5-5", user("q"), toolUse, system("s"), toolResult),
	} {
		if r.status != 400 {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	// A user message after a user message is merged, not refused.
	if r := anthropic("claude-sonnet-5", user("q"), user("again")); r.status != 200 {
		t.Errorf("two user turns: %d %s", r.status, r.body)
	}
	// OpenAI takes developer and system messages anywhere, and the fake records them.
	g.Reset()
	r := post(t, srv, "/v1/responses", nil, apis[1].body("x", map[string]any{"input": []any{
		map[string]any{"role": "developer", "content": "first"}, user("q"), map[string]any{"role": "developer", "content": "mid"}}}))
	if r.status != 200 {
		t.Fatalf("responses developer: %d %s", r.status, r.body)
	}
	r = post(t, srv, "/v1/chat/completions", nil, apis[2].body("x", map[string]any{"messages": []any{
		system("first"), user("q"), map[string]any{"role": "assistant", "content": "a"}, map[string]any{"role": "developer", "content": "mid"}, user("q2")}}))
	if r.status != 200 {
		t.Fatalf("chat developer: %d %s", r.status, r.body)
	}
	got := g.Requests()
	if len(got[0].MidSystem) != 1 || got[0].MidSystem[0] != 2 || len(got[1].MidSystem) != 1 || got[1].MidSystem[0] != 3 {
		t.Fatalf("recorded positions: %+v", got)
	}
}
