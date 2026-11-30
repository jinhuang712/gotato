package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/apps/desktop/harness/catalog"
)

// reply is a whole Anthropic Messages stream that says "pong".
const reply = `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","content":[],"model":"claude-haiku-5-5","stop_reason":null,"usage":{"input_tokens":3,"output_tokens":0}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"pong"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}

event: message_stop
data: {"type":"message_stop"}

`

// One prompt runs through the harness with no window, on the model
// GOTATO_MODEL names and its provider as the models file states it: every
// line printed is JSON, the reply's text is among the Events, and the last Event says the Run
// completed.
func TestOnePromptPrintsTheRunAsJSONLines(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, reply)
	}))
	defer server.Close()
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, p := range catalog.Embedded().Providers {
		for _, name := range p.Env {
			t.Setenv(name, "")
		}
	}
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Setenv(modelVariable, "anthropic/claude-haiku-5-5")
	dir := filepath.Join(home, ".config", "gotato")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	models := `{"providers": {"anthropic": {"endpoint": "` + server.URL + `/v1/messages"}}}`
	if err := os.WriteFile(filepath.Join(dir, contract.ModelsFile), []byte(models), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := run([]string{"ping"}, &out); err != nil {
		t.Fatalf("run: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	var text strings.Builder
	var last map[string]any
	for _, line := range lines {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("a line is not JSON: %v\n%s", err, line)
		}
		if piece, ok := event["text"].(string); ok && event["kind"] == "text_delta" {
			text.WriteString(piece)
		}
		last = event
	}
	if text.String() != "pong" {
		t.Errorf("the streamed text = %q, want pong", text.String())
	}
	if last["kind"] != "run_ended" || last["status"] != "completed" {
		t.Errorf("the last Event = %v, want a completed run_ended", last)
	}
}

// With no prompt, the command says so and runs nothing.
func TestNoPromptIsAnError(t *testing.T) {
	if err := run(nil, io.Discard); err == nil {
		t.Error("run returned no error with no prompt")
	}
}
