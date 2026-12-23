package wiretest_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models/wiretest"
)

// The tests here speak raw HTTP, so they check the fake against the wire
// formats and need no Gotato code.

type reply struct {
	status int
	body   string
	err    error
}

func post(t *testing.T, srv *httptest.Server, path string, header map[string]string, body any) reply {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	authorize(req)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return reply{err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	return reply{status: resp.StatusCode, body: string(data), err: err}
}

// authorize sets the key each wire API takes it in, and Anthropic's version.
func authorize(req *http.Request) {
	req.Header.Set("Authorization", "Bearer k")
	req.Header.Set("x-api-key", "k")
	req.Header.Set("x-goog-api-key", "k")
	req.Header.Set("anthropic-version", "2023-06-01")
}

// events returns the data of each SSE event.
func events(body string) []string {
	var out []string
	sc := bufio.NewScanner(strings.NewReader(body))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			out = append(out, data)
		}
	}
	return out
}

// answerText joins the text deltas of a stream.
func answerText(body string) string {
	var out strings.Builder
	for _, e := range events(body) {
		var ev struct {
			Type    string          `json:"type"`
			Delta   json.RawMessage `json:"delta"`
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Candidates []struct {
				Content struct {
					Parts []struct {
						Thought bool   `json:"thought"`
						Text    string `json:"text"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
		}
		if json.Unmarshal([]byte(e), &ev) != nil || strings.Contains(ev.Type, "reasoning") {
			continue
		}
		var s string
		var obj struct {
			Text string `json:"text"`
		}
		switch {
		case json.Unmarshal(ev.Delta, &s) == nil && s != "":
			out.WriteString(s)
		case json.Unmarshal(ev.Delta, &obj) == nil:
			out.WriteString(obj.Text)
		}
		for _, c := range ev.Choices {
			out.WriteString(c.Delta.Content)
		}
		for _, cand := range ev.Candidates {
			for _, p := range cand.Content.Parts {
				if !p.Thought {
					out.WriteString(p.Text)
				}
			}
		}
	}
	return out.String()
}

func user(text string) map[string]any { return map[string]any{"role": "user", "content": text} }

// anthropicResult is the user turn that carries a Tool's result to the
// Messages API.
func anthropicResult(id, content string) map[string]any {
	return map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": content}}}
}

// echoTools declares the Tool "echo", which takes a string value, as the wire
// API named api writes a Tool.
func echoTools(api string) []any {
	schema := map[string]any{"type": "object", "properties": map[string]any{"value": map[string]any{"type": "string"}}}
	switch api {
	case wiretest.APIAnthropic:
		return []any{map[string]any{"name": "echo", "input_schema": schema}}
	case wiretest.APIResponses:
		return []any{map[string]any{"type": "function", "name": "echo", "parameters": schema}}
	case wiretest.APIChat:
		return []any{map[string]any{"type": "function", "function": map[string]any{"name": "echo", "parameters": schema}}}
	}
	return []any{map[string]any{"functionDeclarations": []any{map[string]any{"name": "echo", "parametersJsonSchema": schema}}}}
}

var apis = []struct {
	name, path string
	body       func(text string, extra map[string]any) map[string]any
}{
	{wiretest.APIAnthropic, "/v1/messages", func(text string, extra map[string]any) map[string]any {
		b := map[string]any{"model": "claude-sonnet-5-5", "max_tokens": 1000, "stream": true, "messages": []any{user(text)}}
		maps.Copy(b, extra)
		return b
	}},
	{wiretest.APIResponses, "/v1/responses", func(text string, extra map[string]any) map[string]any {
		b := map[string]any{"model": "gpt-6", "stream": true, "store": false, "input": []any{user(text)}}
		maps.Copy(b, extra)
		return b
	}},
	{wiretest.APIChat, "/v1/chat/completions", func(text string, extra map[string]any) map[string]any {
		b := map[string]any{"model": "gpt-6", "stream": true, "stream_options": map[string]any{"include_usage": true}, "messages": []any{user(text)}}
		maps.Copy(b, extra)
		return b
	}},
	{wiretest.APIGemini, "/v1beta/models/gemini-2.5-flash:streamGenerateContent?alt=sse", func(text string, extra map[string]any) map[string]any {
		b := map[string]any{"contents": []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": text}}}}}
		for k, v := range extra {
			switch k {
			case "max_tokens", "max_output_tokens":
				b["generationConfig"] = map[string]any{"maxOutputTokens": v}
			default:
				b[k] = v
			}
		}
		return b
	}},
}

// field returns m[key] as a T, and fails the test, naming what it got, when it
// is another type.
func field[T any](t *testing.T, m map[string]any, key string) T {
	t.Helper()
	v, ok := m[key].(T)
	if !ok {
		t.Fatalf("field %q = %T, want %T", key, m[key], v)
	}
	return v
}
