package protocol

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/models"
)

// call runs a tool with arguments marshaled from args.
func call(t *testing.T, tool models.Tool, session models.SessionID, args any) models.ToolResult {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	result, err := tool.Execute(context.Background(), models.ToolUse{SessionID: session, ToolID: tool.Spec().ID, Arguments: raw}, nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	return result
}

func steps(states ...contract.StepState) []contract.Step {
	out := make([]contract.Step, len(states))
	for i, state := range states {
		out[i] = contract.Step{Label: "step", State: state}
	}
	return out
}

func TestUpdateSessionSpec(t *testing.T) {
	spec := UpdateSession().Spec()
	if spec.ID != contract.ToolUpdateSession || spec.Effect != models.ToolEffectRead {
		t.Errorf("spec = %s %s, want %s read", spec.ID, spec.Effect, contract.ToolUpdateSession)
	}
	if spec.Description == "" || len(spec.InputSchema) == 0 {
		t.Errorf("spec has no description or schema")
	}
}

func TestUpdateSessionNotesAReport(t *testing.T) {
	update := contract.SessionUpdate{Title: "Fix the build", Steps: steps(
		contract.StepDone, contract.StepDone, contract.StepInProgress, contract.StepPending, contract.StepBlocked)}
	result := call(t, UpdateSession(), "s", update)
	if result.Status != models.ToolResultStatusOK {
		t.Fatalf("status = %s (%s), want ok", result.Status, result.SafeError)
	}
	if got := models.TextOf(models.Message{Parts: result.Content}); got != "Noted: 2 of 5 steps done." {
		t.Errorf("answer = %q", got)
	}
	result = call(t, UpdateSession(), "s", contract.SessionUpdate{Status: "Reading the code"})
	if got := models.TextOf(models.Message{Parts: result.Content}); result.Status != models.ToolResultStatusOK || got != "Noted." {
		t.Errorf("status-only answer = %s %q", result.Status, got)
	}
}

func TestUpdateSessionRefusals(t *testing.T) {
	many := make([]contract.Step, maxSteps+1)
	for i := range many {
		many[i] = contract.Step{Label: "s", State: contract.StepPending}
	}
	cases := map[string]contract.SessionUpdate{
		"no field":        {Title: "  "},
		"empty label":     {Steps: []contract.Step{{Label: " ", State: contract.StepPending}}},
		"unknown state":   {Steps: []contract.Step{{Label: "a", State: "later"}}},
		"too many steps":  {Steps: many},
		"long title":      {Title: strings.Repeat("é", maxTitleChars+1)},
		"two in progress": {Steps: steps(contract.StepInProgress, contract.StepInProgress)},
	}
	for name, update := range cases {
		result := call(t, UpdateSession(), "s", update)
		if result.Status != models.ToolResultStatusFailed || result.SafeError == "" {
			t.Errorf("%s: status %s, error %q; want a failed result with a reason", name, result.Status, result.SafeError)
		}
	}
	ok := call(t, UpdateSession(), "s", contract.SessionUpdate{Title: strings.Repeat("é", maxTitleChars)})
	if ok.Status != models.ToolResultStatusOK {
		t.Errorf("a title of %d characters is refused: %s", maxTitleChars, ok.SafeError)
	}
}
