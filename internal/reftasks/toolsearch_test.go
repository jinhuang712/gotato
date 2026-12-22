package reftasks_test

import (
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/models"
)

// The tool_search task reaches Tools every way there is: by the Tool list, by
// pick of a name, a query and a group, and by a call of an undeclared Tool's
// own name. A step is what the Model wrote; a call through call also says the
// Tool that ran.
func TestToolSearchReachesToolsEveryWay(t *testing.T) {
	s, answers := play(t, reftasks.ToolSearchTask())
	var steps []string
	failed := 0
	for _, message := range s.Messages() {
		for _, call := range message.ToolCalls {
			steps = append(steps, stepOf(call))
		}
		if message.ToolResult != nil && message.ToolResult.Status != models.ToolResultStatusOK {
			failed++
		}
	}
	want := []string{
		"orders.lookup", `pick{"query":"shop.invoice"}`, "call shop.invoice",
		`pick{"query":"shipping parcel"}`, "call carrier.quote",
		`pick{"query":"warehouse"}`, `pick{"query":"warehouse.stock"}`, "call warehouse.stock",
		"warehouse.reserve",
		`pick{"query":"shop.address"}`, "call shop.address",
		"call carrier.track",
	}
	if got := strings.Join(steps, "\n"); got != strings.Join(want, "\n") {
		t.Fatalf("steps:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
	if failed != 0 {
		t.Fatalf("%d failed Tool Results, want none", failed)
	}
	if err := reftasks.ToolSearchTask().Check(answers); err != nil {
		t.Fatal(err)
	}
}

// stepOf says what the Model wrote for one call.
func stepOf(call models.ToolCall) string {
	written, arguments := call.Written()
	switch written {
	case models.PickToolName:
		return written + string(arguments)
	case models.CallToolName:
		return written + " " + call.ToolID
	}
	return written
}

// A real model needs facts it can report in ordinary prose. Echoing user
// words or the scripted model's argument list does not prove a tool ran.
func TestToolSearchChecksFactsFromTheTools(t *testing.T) {
	task := reftasks.ToolSearchTask()
	_, answers := play(t, task)
	if !strings.Contains(answers[0], "processing") {
		t.Errorf("order must still allow an address change: %q", answers[0])
	}
	for i, prompt := range task.Prompts[:6] {
		got := answers[i]
		answers[i] = prompt
		if err := task.Check(answers); err == nil {
			t.Errorf("answer %d passed by repeating the prompt", i+1)
		}
		answers[i] = got
	}
	answers[3] = "Held two units. Reservation H-8-TEA-1-2."
	if err := task.Check(answers); err != nil {
		t.Error(err)
	}
	answers[3] = "Cannot hold units=2 for a shipped order."
	if err := task.Check(answers); err == nil {
		t.Error("a refusal without a reservation passed")
	}
}

func TestToolSearchAnswersCheckStatusAndWholeFacts(t *testing.T) {
	task := reftasks.ToolSearchTask()
	answers := []string{
		"Order 8 is being processed, invoice INV-8.", "That costs 14,75 EUR.",
		"12 units.", "Reservation H-8-TEA-1-2.", "Reference ADDR-8-73.",
		"The parcel was scanned in grenoble.", "INV-8",
	}
	if err := task.Check(answers); err != nil {
		t.Error(err)
	}
	for i, wrong := range []string{"Shipped, invoice INV-8", "114.75 EUR", "120 units", "H-8-TEA-1-20", "ADDR-8-730", "Paris", "INV-80"} {
		prev := answers[i]
		answers[i] = wrong
		if err := task.Check(answers); err == nil {
			t.Errorf("accepted %q for prompt %d", wrong, i+1)
		}
		answers[i] = prev
	}
}
