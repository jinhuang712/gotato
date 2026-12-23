package protocol

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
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

// nobody is a titleByPerson for Sessions whose title the person did not give.
func nobody(models.SessionID) bool { return false }

func steps(states ...contract.StepState) []contract.Step {
	out := make([]contract.Step, len(states))
	for i, state := range states {
		out[i] = contract.Step{Label: "step", State: state}
	}
	return out
}

func TestUpdateSessionSpec(t *testing.T) {
	spec := UpdateSession(nobody).Spec()
	if spec.ID != contract.ToolUpdateSession || spec.Effect != models.ToolEffectRead {
		t.Errorf("spec = %s %s, want %s read", spec.ID, spec.Effect, contract.ToolUpdateSession)
	}
	if spec.Description == "" || len(spec.InputSchema) == 0 {
		t.Error("spec has no description or schema")
	}
}

func TestUpdateSessionNotesAReport(t *testing.T) {
	update := contract.SessionUpdate{Title: "Fix the build", Steps: steps(
		contract.StepDone, contract.StepDone, contract.StepInProgress, contract.StepPending, contract.StepBlocked)}
	result := call(t, UpdateSession(nobody), "s", update)
	if result.Status != models.ToolResultStatusOK {
		t.Fatalf("status = %s (%s), want ok", result.Status, result.SafeError)
	}
	if got := models.TextOf(models.Message{Parts: result.Content}); got != "Noted: 2 of 5 steps done." {
		t.Errorf("answer = %q", got)
	}
	result = call(t, UpdateSession(nobody), "s", contract.SessionUpdate{Status: "Reading the code"})
	if got := models.TextOf(models.Message{Parts: result.Content}); result.Status != models.ToolResultStatusOK || got != "Noted." {
		t.Errorf("status-only answer = %s %q", result.Status, got)
	}
}

// An empty list of steps is a report of its own, since it is how an Agent
// clears the list the person sees.
func TestUpdateSessionTakesAnEmptyList(t *testing.T) {
	result := call(t, UpdateSession(nobody), "s", contract.SessionUpdate{Steps: []contract.Step{}})
	if got := models.TextOf(models.Message{Parts: result.Content}); result.Status != models.ToolResultStatusOK || got != "Noted." {
		t.Errorf("answer = %s %q (%s)", result.Status, got, result.SafeError)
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
		result := call(t, UpdateSession(nobody), "s", update)
		if result.Status != models.ToolResultStatusFailed || result.SafeError == "" {
			t.Errorf("%s: status %s, error %q; want a failed result with a reason", name, result.Status, result.SafeError)
		}
	}
	ok := call(t, UpdateSession(nobody), "s", contract.SessionUpdate{Title: strings.Repeat("é", maxTitleChars)})
	if ok.Status != models.ToolResultStatusOK {
		t.Errorf("a title of %d characters is refused: %s", maxTitleChars, ok.SafeError)
	}
}

// When the person gave the calling Session's title, a report that names a
// title is still accepted, and its answer says the title is not shown.
func TestUpdateSessionSaysATitleThePersonGaveIsNotShown(t *testing.T) {
	named := func(id models.SessionID) bool { return id == "named" }
	tool := UpdateSession(named)
	cases := []struct {
		session models.SessionID
		update  contract.SessionUpdate
		want    string
	}{
		{"named", contract.SessionUpdate{Title: "Fix login"}, "Noted. The person named this conversation, so your title is not shown."},
		{"named", contract.SessionUpdate{Title: "Fix login", Steps: steps(contract.StepDone, contract.StepPending)},
			"Noted: 1 of 2 steps done. The person named this conversation, so your title is not shown."},
		{"named", contract.SessionUpdate{Status: "Reading the code"}, "Noted."},
		{"other", contract.SessionUpdate{Title: "Fix login"}, "Noted."},
	}
	for _, c := range cases {
		result := call(t, tool, c.session, c.update)
		if got := models.TextOf(models.Message{Parts: result.Content}); result.Status != models.ToolResultStatusOK || got != c.want {
			t.Errorf("%s %+v: answer = %s %q, want ok %q", c.session, c.update, result.Status, got, c.want)
		}
	}
	if result := call(t, tool, "named", contract.SessionUpdate{Title: strings.Repeat("x", maxTitleChars+1)}); result.Status != models.ToolResultStatusFailed {
		t.Errorf("a refused report in a named Session = %s, want failed", result.Status)
	}
}

// A title of blanks is no title, so its report is not told that a title is not
// shown.
func TestATitleOfBlanksIsNone(t *testing.T) {
	everybody := func(models.SessionID) bool { return true }
	result := call(t, UpdateSession(everybody), "s", contract.SessionUpdate{Title: "  ", Status: "Reading"})
	if got := models.TextOf(models.Message{Parts: result.Content}); result.Status != models.ToolResultStatusOK || got != "Noted." {
		t.Errorf("answer = %s %q, want %q", result.Status, got, "Noted.")
	}
}
