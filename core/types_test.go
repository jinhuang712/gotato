package core

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

func TestRunResultCloneIsolatesErrorDetails(t *testing.T) {
	t.Parallel()
	result := RunResult{
		Status: RunStatusFailed,
		Error:  &models.RuntimeError{Code: models.CodeToolExecutionFailure, Message: "boom", Details: map[string]string{"tool": "echo"}},
	}
	clone := result.Clone()
	clone.Error.Details["tool"] = "changed"
	if result.Error.Details["tool"] != "echo" {
		t.Fatal("RunResult.Clone shares RuntimeError.Details with the original")
	}
}

// A Tool Result over MaxMessageBytes does not end the Run after the Tool ran:
// the Model gets a failed Result that says why.
func TestOversizedToolResultIsAFailedResultNotAFailedRun(t *testing.T) {
	t.Parallel()
	session, err := NewSession(context.Background(), WithModel(echoToolModel("call-1")), WithTools(bigTool{size: 5000}), WithLimits(Limits{MaxMessageBytes: 1000}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	result, err := session.Prompt(context.Background(), models.UserMessage("go"))
	if err != nil || result.Status != RunStatusCompleted {
		t.Fatalf("status %q, err %v", result.Status, err)
	}
	var found models.Message
	for _, m := range session.Transcript().Messages() {
		if m.ToolResult != nil {
			found = m
		}
	}
	if r := found.ToolResult; r == nil || r.Status != models.ToolResultStatusFailed || !r.Executed || r.Content != nil {
		t.Fatalf("tool result = %+v, want failed and executed with output in Parts alone", r)
	}
	if text := models.TextOf(found); !strings.Contains(text, "too large") {
		t.Fatalf("notice = %q", text)
	}
}

func runIDsOf(messages []models.Message) map[models.RunID]int {
	out := map[models.RunID]int{}
	for _, message := range messages {
		out[message.RunID]++
	}
	return out
}

// Every Message a Run commits carries the Run's ID: the prompt, each reply,
// and each tool result; a later Run's carry its own.
func TestMessagesCarryTheRunThatCommittedThem(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{toolCallScript(), finalScript("done"), finalScript("second")}}
	agent, err := NewSession(context.Background(), WithModel(model), WithTools(&scriptedTool{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	first, err := agent.Prompt(context.Background(), models.UserMessage("use tool"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := agent.Prompt(context.Background(), models.UserMessage("again"))
	if err != nil {
		t.Fatal(err)
	}
	messages := agent.Transcript().Messages()
	if len(messages) != 6 {
		t.Fatalf("%d Messages, want 6 (prompt, tool call, tool result, reply; prompt, reply)", len(messages))
	}
	for i, message := range messages {
		want := first.RunID
		if i >= 4 {
			want = second.RunID
		}
		if message.RunID != want || want == "" {
			t.Fatalf("Message %d (%s) has RunID %q, want %q", i, message.Role, message.RunID, want)
		}
	}
	if first.RunID == second.RunID {
		t.Fatal("two Runs share a RunID")
	}
}

// A Steer and a FollowUp the Run takes in belong to that Run.
func TestSteeredMessagesCarryTheirRun(t *testing.T) {
	t.Parallel()
	model := &recordingModel{
		scripts: [][]models.ModelEvent{toolCallScript(), finalScript("done"), finalScript("after follow-up")},
		started: make(chan int, 8),
		gate:    make(chan struct{}, 8),
	}
	agent, err := NewSession(context.Background(), WithModel(model), WithTools(&scriptedTool{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	type outcome struct {
		result RunResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, runErr := agent.Prompt(context.Background(), models.UserMessage("use tool"))
		done <- outcome{result, runErr}
	}()
	waitForCall(t, model.started, 0)
	if err := agent.Steer(context.Background(), models.UserMessage("prefer metric units")); err != nil {
		t.Fatal(err)
	}
	if err := agent.FollowUp(context.Background(), models.UserMessage("and then summarize")); err != nil {
		t.Fatal(err)
	}
	model.gate <- struct{}{}
	waitForCall(t, model.started, 1)
	model.gate <- struct{}{}
	waitForCall(t, model.started, 2)
	model.gate <- struct{}{}
	got := <-done
	if got.err != nil {
		t.Fatal(got.err)
	}
	steered := 0
	for _, message := range agent.Transcript().Messages() {
		if message.RunID != got.result.RunID {
			t.Fatalf("%s Message %q has RunID %q, want the Run's %q", message.Role, models.TextOf(message), message.RunID, got.result.RunID)
		}
		if text := models.TextOf(message); text == "prefer metric units" || text == "and then summarize" {
			steered++
		}
	}
	if steered != 2 {
		t.Fatalf("found %d steered Messages, want 2", steered)
	}
}

// The continuation the Loop writes after a cut-off Turn belongs to the Run.
func TestContinuationMessageCarriesTheRun(t *testing.T) {
	t.Parallel()
	cut := []models.ModelEvent{{Kind: models.ModelEventKindReasoningDelta, Text: "thinking"}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonMaxTokens}}
	limits := DefaultLimits()
	limits.MaxTruncatedContinuations = 2
	model := &recordingModel{scripts: [][]models.ModelEvent{cut, finalScript("done")}}
	agent, err := NewSession(context.Background(), WithModel(model), WithLimits(limits))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	result, err := agent.Prompt(context.Background(), models.UserMessage("work"))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, message := range agent.Transcript().Messages() {
		if message.RunID != result.RunID {
			t.Fatalf("%s Message has RunID %q, want %q", message.Role, message.RunID, result.RunID)
		}
		found = found || models.TextOf(message) == TruncatedContinuationText
	}
	if !found {
		t.Fatal("no continuation Message in the Transcript")
	}
}

// History a Session starts with did not come from a Run: its RunID stays
// empty, and the Run's own Messages carry the Run's.
func TestHistoryOutsideARunHasNoRunID(t *testing.T) {
	t.Parallel()
	history := &memoryTranscript{messages: []models.Message{models.UserMessage("earlier"), models.AssistantMessage("earlier reply")}}
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("ok")}}
	agent, err := NewSession(context.Background(), WithModel(model), WithTranscript(history))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	result, err := agent.Prompt(context.Background(), models.UserMessage("now"))
	if err != nil {
		t.Fatal(err)
	}
	counts := runIDsOf(agent.Transcript().Messages())
	if counts[""] != 2 || counts[result.RunID] != 2 {
		t.Fatalf("RunIDs = %v, want 2 empty and 2 of the Run", counts)
	}
}

// A RunID is a record. It must not reach the model: ForModel drops it, the
// request built from a transcript is the same bytes with or without it, and
// the model sees nothing of it.
func TestRunIDNeverReachesTheModel(t *testing.T) {
	t.Parallel()
	with := []models.Message{
		{ID: "m1", RunID: "run-secret-1", Role: models.RoleUser, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "hi"}}},
		{ID: "m2", RunID: "run-secret-1", Role: models.RoleAssistant, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "hello"}}},
	}
	without := []models.Message{with[0], with[1]}
	without[0].RunID, without[1].RunID = "", ""

	got, _ := json.Marshal(ForModel(with))
	want, _ := json.Marshal(ForModel(without))
	if !bytes.Equal(got, want) || strings.Contains(string(got), "run-secret") {
		t.Fatalf("ForModel kept the RunID:\n%s\nwant\n%s", got, want)
	}

	a := &recordingModel{scripts: [][]models.ModelEvent{finalScript("ok")}}
	b := &recordingModel{scripts: [][]models.ModelEvent{finalScript("ok")}}
	for model, history := range map[*recordingModel][]models.Message{a: with, b: without} {
		agent, err := NewSession(context.Background(), WithModel(model), WithTranscript(&memoryTranscript{messages: append([]models.Message(nil), history...)}))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := agent.Prompt(context.Background(), models.UserMessage("next")); err != nil {
			t.Fatal(err)
		}
		_ = agent.Close(context.Background())
	}
	requestA, _ := json.Marshal(a.requests[0])
	requestB, _ := json.Marshal(b.requests[0])
	if !bytes.Equal(requestA, requestB) || strings.Contains(string(requestA), "run-secret") {
		t.Fatalf("a RunID changed the request:\n%s\n%s", requestA, requestB)
	}
}
