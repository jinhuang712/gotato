package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/gotato"
)

// reply is a whole Anthropic Messages stream that says "pong" in two pieces.
const reply = `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","content":[],"model":"claude-haiku-5-5","stop_reason":null,"usage":{"input_tokens":3,"output_tokens":0}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"po"}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ng"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}

event: message_stop
data: {"type":"message_stop"}

`

// A Session on the provider sends the model, the version, the key and the
// effort the Config names, and reads the streamed reply as its final Message.
func TestASessionSendsTheConfigAndReadsTheStream(t *testing.T) {
	var header http.Header
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header = r.Header.Clone()
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("request body is not JSON: %v\n%s", err, raw)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, reply)
	}))
	defer server.Close()

	m, err := New(Config{Endpoint: server.URL, APIKey: "test-key", Model: "claude-haiku-5-5", Effort: "xhigh"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	s, err := gotato.NewSession(ctx, gotato.WithModel(m))
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(ctx); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	result, err := s.Prompt(ctx, gotato.UserMessage("ping"))
	if err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	if result.FinalMessage == nil || gotato.TextOf(*result.FinalMessage) != "pong" {
		t.Errorf("final message = %+v, want the text pong", result.FinalMessage)
	}
	checkRequest(t, header, body)
}

// checkRequest checks the headers and the body of the request the Session sent.
func checkRequest(t *testing.T, header http.Header, body map[string]any) {
	t.Helper()
	if got := header.Get("anthropic-version"); got != DefaultVersion {
		t.Errorf("anthropic-version = %q, want %q", got, DefaultVersion)
	}
	if got := header.Get("x-api-key"); got != "test-key" {
		t.Errorf("x-api-key = %q, want test-key", got)
	}
	if got := body["model"]; got != "claude-haiku-5-5" {
		t.Errorf("model = %v, want claude-haiku-5-5", got)
	}
	config, _ := body["output_config"].(map[string]any)
	if got := config["effort"]; got != "xhigh" {
		t.Errorf("output_config.effort = %v, want xhigh", got)
	}
	if _, sent := body["temperature"]; sent {
		t.Errorf("the request sends a temperature, which version %s refuses", DefaultVersion)
	}
}

// With no effort named, the request leaves output_config out, so the
// provider's own default holds.
func TestNoEffortSendsNoOutputConfig(t *testing.T) {
	var raw string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		raw = string(b)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, reply)
	}))
	defer server.Close()

	m, err := New(Config{Endpoint: server.URL, APIKey: "k", Model: "claude-haiku-5-5"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	s, err := gotato.NewSession(ctx, gotato.WithModel(m))
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(ctx); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	if _, err := s.Prompt(ctx, gotato.UserMessage("ping")); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	if strings.Contains(raw, "output_config") {
		t.Errorf("the request names output_config with no effort set:\n%s", raw)
	}
}

// A Config with no model or no key is refused before any call.
func TestAConfigWithoutAModelOrAKeyIsRefused(t *testing.T) {
	for name, config := range map[string]Config{
		"no model": {APIKey: "k"},
		"no key":   {Model: "claude-haiku-5-5"},
	} {
		if _, err := New(config); err == nil {
			t.Errorf("%s: New returned no error", name)
		}
	}
}
