package reftasks_test

import (
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/models"
)

// The tool_search task loads Tools every way search_tools allows and calls one
// before it is loaded.
func TestToolSearchLoadsToolsEveryWay(t *testing.T) {
	s, answers := play(t, reftasks.ToolSearchTask())
	var steps []string
	failed := 0
	for _, message := range s.Messages() {
		for _, call := range message.ToolCalls {
			step := call.ToolID
			if call.ToolID == models.SearchToolName {
				step += string(call.Arguments)
			}
			steps = append(steps, step)
		}
		if message.ToolResult != nil && message.ToolResult.Status != models.ToolResultStatusOK {
			failed++
		}
	}
	want := []string{
		"orders.lookup", `search_tools{"names":["shop.invoice"]}`, "shop.invoice",
		`search_tools{"queries":["shipping parcel"]}`, "carrier.quote",
		`search_tools{"toolset":"warehouse"}`, `search_tools{"names":["warehouse.stock"]}`, "warehouse.stock",
		"warehouse.reserve", "warehouse.reserve",
		`search_tools{"names":["shop.address"]}`, "shop.address",
		"carrier.track",
	}
	if got := strings.Join(steps, "\n"); got != strings.Join(want, "\n") {
		t.Fatalf("steps:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
	if failed != 1 {
		t.Fatalf("%d failed Tool Results, want the one call to a Tool that was not loaded", failed)
	}
	if err := reftasks.ToolSearchTask().Check(answers); err != nil {
		t.Fatal(err)
	}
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
