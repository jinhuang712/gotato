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
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models/catalog"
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

// fakeProvider points the person's models file, under a temporary home, at
// a fake Anthropic endpoint served by handler, with a test key and
// GOTATO_MODEL set.
func fakeProvider(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, p := range catalog.Embedded().Providers {
		for _, name := range p.Env {
			t.Setenv(name, "")
		}
	}
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Setenv(modelVariable, "anthropic/claude-haiku-5-5")
	t.Setenv(promptsVariable, "")
	dir := filepath.Join(home, ".config", "gotato")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	models := `{"providers": {"anthropic": {"endpoint": "` + server.URL + `/v1/messages"}}}`
	if err := os.WriteFile(filepath.Join(dir, contract.ModelsFile), []byte(models), 0o600); err != nil {
		t.Fatal(err)
	}
}

// pong answers every request with the reply "pong".
func pong(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = io.WriteString(w, reply)
}

// eventsOf parses the lines printed, failing on one that is not JSON.
func eventsOf(t *testing.T, out string) []map[string]any {
	t.Helper()
	var events []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("a line is not JSON: %v\n%s", err, line)
		}
		events = append(events, event)
	}
	return events
}

// ofKind is the events of one kind.
func ofKind(events []map[string]any, kind string) []map[string]any {
	var out []map[string]any
	for _, e := range events {
		if e["kind"] == kind {
			out = append(out, e)
		}
	}
	return out
}

// One prompt runs through the harness with no window, on the model
// GOTATO_MODEL names and its provider as the models file states it: every
// line printed is JSON, the reply's text is among the Events, and the last
// Event says the Run completed.
func TestOnePromptPrintsTheRunAsJSONLines(t *testing.T) {
	fakeProvider(t, pong)
	var out bytes.Buffer
	if err := run([]string{"ping"}, &out, io.Discard); err != nil {
		t.Fatalf("run: %v", err)
	}
	events := eventsOf(t, out.String())
	var text strings.Builder
	for _, e := range ofKind(events, "text_delta") {
		text.WriteString(e["text"].(string))
	}
	if text.String() != "pong" {
		t.Errorf("the streamed text = %q, want pong", text.String())
	}
	last := events[len(events)-1]
	if last["kind"] != "run_ended" || last["status"] != "completed" {
		t.Errorf("the last Event = %v, want a completed run_ended", last)
	}
}

// writePrompts writes prompts to a file as a JSON array and names it in
// GOTATO_PROMPTS.
func writePrompts(t *testing.T, prompts ...string) {
	t.Helper()
	raw, err := json.Marshal(prompts)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "prompts.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(promptsVariable, path)
}

// The prompts of the file GOTATO_PROMPTS names go to one Session in order,
// each after the Run before it: three Runs complete, their Events are
// printed in order, and the last request carries the earlier prompts as its
// history.
func TestSeveralPromptsRunInOneConversation(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	fakeProvider(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(body))
		mu.Unlock()
		pong(w, r)
	})
	writePrompts(t, "first question", "second question", "third question")
	var out bytes.Buffer
	if err := run(nil, &out, io.Discard); err != nil {
		t.Fatalf("run: %v", err)
	}
	events := eventsOf(t, out.String())
	starts, ends := ofKind(events, "run_started"), ofKind(events, "run_ended")
	if len(starts) != 3 || len(ends) != 3 {
		t.Fatalf("%d run_started and %d run_ended, want 3 of each", len(starts), len(ends))
	}
	for i, end := range ends {
		if end["status"] != "completed" || end["run_id"] != starts[i]["run_id"] {
			t.Errorf("Run %d ended as %v, want its own completed run_ended", i+1, end)
		}
	}
	if last := events[len(events)-1]; last["kind"] != "run_ended" {
		t.Errorf("the last Event = %v, want the last run_ended", last["kind"])
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 3 || !strings.Contains(bodies[2], "first question") || !strings.Contains(bodies[2], "second question") {
		t.Errorf("the third request does not carry the conversation so far: %d requests", len(bodies))
	}
}

// A problem of the person's files, such as a key of the models file that
// names nothing, is said beside the Events, and the prompt still runs.
func TestAProblemOfThePersonsFilesIsSaid(t *testing.T) {
	fakeProvider(t, pong)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".config", "gotato", contract.ModelsFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	misspelled := strings.Replace(string(raw), `"endpoint"`, `"thinking_bindings": true, "endpoint"`, 1)
	if err := os.WriteFile(path, []byte(misspelled), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, notes bytes.Buffer
	if err := run([]string{"ping"}, &out, &notes); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.Contains(notes.String(), contract.ModelsFile) || !strings.Contains(notes.String(), `"thinking_bindings"`) {
		t.Errorf("the command said %q, want the problem of %s that names the key", notes.String(), contract.ModelsFile)
	}
	if ends := ofKind(eventsOf(t, out.String()), "run_ended"); len(ends) != 1 || ends[0]["status"] != "completed" {
		t.Errorf("run_ended = %v, want one Run that completed", ends)
	}
}

// A Run that does not complete ends the command with an error, and the
// prompts after it are not sent.
func TestARunThatFailsStopsThePrompts(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	fakeProvider(t, func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		requests++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"too many images"}}`)
	})
	writePrompts(t, "first", "second")
	var out bytes.Buffer
	err := run(nil, &out, io.Discard)
	if err == nil {
		t.Fatal("run returned no error for a Run that failed")
	}
	// The command and the Event both say what the provider answered.
	const answer = "model: HTTP 400: too many images"
	if !strings.Contains(err.Error(), answer) {
		t.Errorf("the command's error is %q, want the provider's answer %q in it", err, answer)
	}
	events := eventsOf(t, out.String())
	ends := ofKind(events, "run_ended")
	if len(ends) != 1 || ends[0]["status"] == "completed" {
		t.Fatalf("run_ended = %v, want one Run that did not complete", ends)
	}
	if ends[0]["error"] != answer {
		t.Errorf("run_ended says %v, want the provider's answer %q", ends[0]["error"], answer)
	}
	mu.Lock()
	defer mu.Unlock()
	if requests != 1 {
		t.Errorf("%d requests, want only the first prompt's", requests)
	}
}

// With no prompt, with prompts given both ways, or with a prompts file that
// is not a list of prompts, the command says so and runs nothing.
func TestPromptsThatCannotBeReadAreAnError(t *testing.T) {
	dir := t.TempDir()
	bad := map[string]string{"empty": `[]`, "blank": `["a", " "]`, "not a list": `"a"`}
	for name, content := range bad {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := promptsOf(nil, path); err == nil {
			t.Errorf("%s: no error for %s", name, content)
		}
	}
	if _, err := promptsOf(nil, ""); err == nil {
		t.Error("no error with no prompt")
	}
	if _, err := promptsOf([]string{"a"}, filepath.Join(dir, "empty")); err == nil {
		t.Error("no error with prompts given both ways")
	}
	if _, err := promptsOf(nil, filepath.Join(dir, "missing")); err == nil {
		t.Error("no error for a missing prompts file")
	}
}

// With no prompt, the command says so and runs nothing.
func TestNoPromptIsAnError(t *testing.T) {
	t.Setenv(promptsVariable, "")
	if err := run(nil, io.Discard, io.Discard); err == nil {
		t.Error("run returned no error with no prompt")
	}
}
