package core

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// The history part is read alone: no Session, no Run.

func TestHistoryTracksTheEncodedSizeAsItCommits(t *testing.T) {
	t.Parallel()
	h := &sessionHistory{transcript: &memoryTranscript{}}
	for _, text := range []string{"one", "two", "three"} {
		if err := h.commit(Limits{}.withDefaults(), models.UserMessage(text)); err != nil {
			t.Fatal(err)
		}
	}
	messages, failure := h.messages()
	if failure != nil || len(messages) != 3 {
		t.Fatalf("messages = %d, %v", len(messages), failure)
	}
	encoded, _ := json.Marshal(messages)
	incremental := h.size
	if want := uint64(len(encoded)) - 2; incremental != want {
		t.Fatalf("size tracked as %d, the encoded array without its brackets is %d", incremental, want)
	}
	// Measuring again gives the same number: it is what a loaded Session starts from.
	h.size = 0
	if err := h.measure(); err != nil || h.size != incremental {
		t.Fatalf("measure = %d, %v, want %d", h.size, err, incremental)
	}
}

func TestHistoryRefusesWhatTheLimitsRefuse(t *testing.T) {
	t.Parallel()
	h := &sessionHistory{transcript: &memoryTranscript{}}
	limits := Limits{MaxMessages: 1}.withDefaults()
	if err := h.commit(limits, models.UserMessage("first")); err != nil {
		t.Fatal(err)
	}
	if err := h.commit(limits, models.UserMessage("second")); err == nil {
		t.Fatal("a Message past MaxMessages was committed")
	}
	// The closing results of a failed Run are exempt.
	if err := h.commit(unbounded, models.UserMessage("closing")); err != nil {
		t.Fatalf("a commit that does not enforce was refused: %v", err)
	}
	if n, _ := h.len(); n != 2 {
		t.Fatalf("history holds %d Messages, want 2", n)
	}
}

// A Tool Result too large for one Message is replaced by a failed one that says
// why, and that is what the history keeps: the Tool ran, and the Run goes on.
func TestHistoryReplacesAnOversizedToolResult(t *testing.T) {
	t.Parallel()
	session := &Session{def: sessionDef{limits: Limits{MaxMessageBytes: 1500}.withDefaults()}, history: sessionHistory{transcript: &memoryTranscript{}}}
	r := &run{s: session, id: "run-1"}
	big := models.ToolResult{CallID: "call-1", Status: models.ToolResultStatusOK, Executed: true, Content: []models.ContentPart{{Kind: models.ContentKindText, Text: strings.Repeat("x", 6000)}}}

	result, err := r.commitToolResult(big)
	if err != nil {
		t.Fatal(err)
	}
	committed := session.events.staged[0].(ToolResultCommitted).Message
	if result.Status != models.ToolResultStatusFailed || !result.Executed || !strings.Contains(result.SafeError, "too large") {
		t.Fatalf("result = %+v, want the failed stand-in that keeps Executed", result)
	}
	if len(committed.Parts) != 1 || !strings.Contains(committed.Parts[0].Text, "too large") || committed.ToolResult.Status != models.ToolResultStatusFailed {
		t.Fatalf("committed Message = %+v", committed)
	}
	if committed.ToolResult.Content != nil {
		t.Fatalf("oversized replacement duplicated Parts in ToolResult.Content: %+v", committed.ToolResult.Content)
	}
	stored, _ := session.history.messages()
	if len(stored) != 1 || models.TextOf(stored[0]) != committed.Parts[0].Text || stored[0].ToolResult.Content != nil {
		t.Fatalf("history did not keep just the replacement in Parts: %+v", stored)
	}

	// A result that fits is committed as it is.
	small := models.ToolResult{CallID: "call-2", Status: models.ToolResultStatusOK, Executed: true, Content: []models.ContentPart{{Kind: models.ContentKindText, Text: "ok"}}}
	if got, err := r.commitToolResult(small); err != nil || got.Status != models.ToolResultStatusOK {
		t.Fatalf("a result that fits = %+v, %v", got, err)
	}
}

func TestRunPartCountsAbortWritesToTheirEnd(t *testing.T) {
	t.Parallel()
	var r run
	r.aborts.Add(1)
	waited := make(chan struct{})
	go func() { r.aborts.Wait(); close(waited) }()
	select {
	case <-waited:
		t.Fatal("Wait returned with an abort write in flight")
	case <-time.After(20 * time.Millisecond):
	}
	r.aborts.Done()
	select {
	case <-waited:
	case <-time.After(time.Second):
		t.Fatal("Wait did not return after the write finished")
	}
}
