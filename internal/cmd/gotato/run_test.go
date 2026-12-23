package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

func TestRunCreatesSessionAndPersists(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	out := h.ok("run", "--json", "hello")
	var outcome runOutcome
	h.mustJSON(out, &outcome)
	if outcome.Status != core.RunStatusCompleted || outcome.FinalText != "echo: hello" || outcome.SessionID == "" || outcome.Messages != 2 {
		t.Fatalf("outcome = %+v", outcome)
	}
	if outcome.RecordEpoch == "" {
		t.Fatalf("the run result carries no record_epoch: %s", out)
	}
	// The session is on disk and lists.
	var list []map[string]any
	h.mustJSON(h.ok("session", "list", "--json"), &list)
	if len(list) != 1 || list[0]["id"] != outcome.SessionID {
		t.Fatalf("list = %v", list)
	}
	// A second run against the same session continues it.
	var second runOutcome
	h.mustJSON(h.ok("run", "--session", outcome.SessionID, "--json", "again"), &second)
	if second.Messages != 4 || second.RunID == outcome.RunID {
		t.Fatalf("second = %+v", second)
	}
	// session show returns the persisted document with both runs.
	var doc map[string]any
	h.mustJSON(h.ok("session", "show", outcome.SessionID, "--json"), &doc)
	if runs, _ := doc["runs"].([]any); len(runs) != 2 {
		t.Fatalf("runs = %v", doc["runs"])
	}
	if messages, _ := doc["messages"].([]any); len(messages) != 4 {
		t.Fatalf("messages = %v", len(messages))
	}
}

func TestDemoToolLoopAndEvents(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	id := h.newSession()

	var outcome runOutcome
	h.mustJSON(h.ok("run", "--session", id, "--model", "demo", "--json", "use-tool"), &outcome)
	if outcome.Metrics.ToolCalls != 1 || outcome.Metrics.Turns != 2 || outcome.FinalText != "demo response: use-tool" {
		t.Fatalf("outcome = %+v", outcome)
	}
	out := h.ok("events", "--session", id, "--jsonl")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	kinds := map[string]int{}
	for _, line := range lines {
		event, err := core.UnmarshalEvent([]byte(line))
		if err != nil {
			t.Fatalf("bad event line %q: %v", line, err)
		}
		kinds[string(event.Kind())]++
	}
	if kinds["run_started"] != 1 || kinds["run_ended"] != 1 || kinds["context_built"] != 2 || kinds["tool_ended"] != 1 {
		t.Fatalf("kinds = %v", kinds)
	}
	// --kind filters.
	out = h.ok("events", "--session", id, "--kind", "turn_ended")
	if got := len(strings.Split(strings.TrimSpace(out), "\n")); got != 2 {
		t.Fatalf("turn_ended lines = %d", got)
	}
	// session events <id> is the same data.
	if h.ok("session", "events", id) != h.ok("events", "--session", id) {
		t.Fatal("session events differs from events --session")
	}
}

func TestRunEventsJSONLStreamsThenResult(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	out := h.ok("run", "--events", "jsonl", "--model", "demo", "use-tool")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) < 5 {
		t.Fatalf("too few lines: %d", len(lines))
	}
	// A Run's stream holds the Session's own stored Events only: the ones that
	// made a new Session, then the Run's. The Instance Events (session_loaded,
	// session_saved) are not in it.
	for i, line := range lines[:len(lines)-1] {
		event, err := core.UnmarshalEvent([]byte(line))
		if err != nil {
			t.Fatalf("line %d %q: %v", i, line, err)
		}
		if i == 0 && event.Kind() != core.EventKindSessionCreated {
			t.Fatalf("first line kind = %s, want session_created", event.Kind())
		}
		if event.Class() == core.EventClassInstance {
			t.Fatalf("line %d is the Instance Event %s", i, event.Kind())
		}
	}
	var last struct {
		Kind   string     `json:"kind"`
		Result runOutcome `json:"result"`
	}
	h.mustJSON(lines[len(lines)-1], &last)
	if last.Kind != "run_result" || last.Result.Status != core.RunStatusCompleted {
		t.Fatalf("last line = %+v", last)
	}
}

func TestStdinPrompt(t *testing.T) {
	t.Parallel()
	var stdout, stderr bytes.Buffer
	home := t.TempDir()
	code := runCLI([]string{"run", "--json", "-"}, strings.NewReader("from stdin"), &stdout, &stderr, func(key string) string {
		if key == "GOTATO_HOME" {
			return home
		}
		return ""
	})
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	var outcome runOutcome
	if err := json.Unmarshal(stdout.Bytes(), &outcome); err != nil || outcome.FinalText != "echo: from stdin" {
		t.Fatalf("outcome = %+v err=%v", outcome, err)
	}
}

// --instruction selects another AgentProfile, a variant of the built-in one: the run
// switches the session to it as its first write, a later run without the flag
// keeps it, and --no-save keeps it to that run only.
func TestRunInstructionSelectsAnAgentUnlessNoSave(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	var created runOutcome
	h.mustJSON(h.ok("run", "--json", "hello"), &created)
	h.ok("run", "--session", created.SessionID, "--instruction", "kept", "--json", "again")
	h.ok("run", "--session", created.SessionID, "--instruction", "dropped", "--no-save", "--json", "once more")
	var doc struct {
		Metadata map[string]string `json:"metadata"`
		Messages []any             `json:"messages"`
	}
	h.mustJSON(h.ok("session", "show", created.SessionID, "--json"), &doc)
	agent := doc.Metadata[agentKey]
	if !strings.HasPrefix(agent, "echo") || agent == "echo" {
		t.Fatalf("agent = %q, want a variant of echo", agent)
	}
	if _, set := doc.Metadata[host.ReservedPrefix+"instruction"]; set {
		t.Fatalf("the instruction was stored as session metadata: %v", doc.Metadata)
	}
	// A run with no flags is a new invocation, and still finds the variant.
	if out := h.ok("context", "build", created.SessionID, "--json"); !strings.Contains(out, "kept") || strings.Contains(out, "dropped") {
		t.Fatalf("the session's instruction is not the saved run's: %s", out)
	}
	var again runOutcome
	h.mustJSON(h.ok("run", "--session", created.SessionID, "--json", "and again"), &again)
	if again.SessionID != created.SessionID || again.Agent != agent {
		t.Fatalf("the second invocation ran agent %q on %s, want %q on %s", again.Agent, again.SessionID, agent, created.SessionID)
	}
	if len(doc.Messages) != 4 {
		t.Fatalf("messages = %d, want 4: the --no-save run left nothing", len(doc.Messages))
	}
}

// A Tool Result over one page is spilled: the Session shows the preview and
// the position of the Entry, and `events` shows tool_result_spilled with its
// size and no body.
func TestALargeToolResultIsSpilledAndShownAsAnEventWithoutItsBody(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	id := h.newSession()
	var outcome runOutcome
	h.mustJSON(h.ok("run", "--session", id, "--model", "demo", "--json", "use-big-tool"), &outcome)
	if outcome.Metrics.ToolCalls != 1 || outcome.Metrics.Turns != 2 {
		t.Fatalf("outcome = %+v", outcome)
	}
	out := h.ok("events", "--session", id, "--kind", "tool_result_spilled")
	var event map[string]any
	h.mustJSON(strings.TrimSpace(out), &event)
	if event["kind"] != "tool_result_spilled" || event["call_id"] != "call-big" || event["tool_id"] != "demo.echo" || jsonField[float64](t, event, "bytes") < 32<<10 {
		t.Fatalf("event = %v", event)
	}
	if _, hasBody := event["body"]; hasBody || len(out) > 4<<10 {
		t.Fatalf("events carries the body (%d bytes)", len(out))
	}
	var doc struct {
		Messages []models.Message `json:"messages"`
	}
	h.mustJSON(h.ok("session", "show", id, "--json"), &doc)
	var message models.Message
	for _, m := range doc.Messages {
		if m.ToolResult != nil {
			message = m
		}
	}
	result, preview := message.ToolResult, models.TextOf(message)
	if result == nil || result.Content != nil || result.Spilled == nil || result.Spilled.Seq == 0 || result.Spilled.Bytes < 32<<10 ||
		!strings.Contains(preview, `read_result(ref="result:call-big", page=1)`) || len(preview) > 9000 {
		t.Fatalf("tool result = %+v, preview = %.200q", result, preview)
	}
}
