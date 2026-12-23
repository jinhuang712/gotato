// Package protocol holds the harness's protocol tools: update_session, through
// which an Agent reports its semantic state, remember, which proposes a rule,
// and one for each skill, which gives the skill's text. None touches
// the workspace.
package protocol

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

const (
	// maxSteps is how many steps one report may hold.
	maxSteps = 20
	// maxTitleChars is how many characters a title may have.
	maxTitleChars = 80
)

const updateSessionDescription = "Report the task's title, what you are doing now, and the whole list of steps with their states. " +
	"Call it at the start of a task of several steps and each time a step changes state. " +
	"A field you leave out keeps what you reported before. " +
	"The person sees the steps until you clear them with an empty list, which you do once they no longer say what you are working on."

// UpdateSession is the tool an Agent reports its semantic state through. It
// stores nothing: the call's arguments are the report, and Clients read them
// from the Session's stream. titleByPerson says whether the person gave the
// calling Session's title, so that the answer tells the Agent its title is
// not shown.
func UpdateSession(titleByPerson func(models.SessionID) bool) models.Tool {
	tool, err := models.NewFuncTool(contract.ToolUpdateSession, updateSessionDescription,
		func(_ context.Context, update contract.SessionUpdate) (models.ToolResult, error) {
			if reason := checkUpdate(update); reason != "" {
				return failed(reason), nil
			}
			return ok(noted(update.Steps), nil), nil
		})
	// [IMPORTANT] the argument struct is fixed in code, so a schema error is a programming error.
	if err != nil {
		panic(fmt.Sprintf("protocol: build %s: %v", contract.ToolUpdateSession, err))
	}
	return models.ToolWithEffect(updateSession{Tool: tool, titleByPerson: titleByPerson}, models.ToolEffectRead)
}

// updateSession answers a report, and says so when the title it names is
// not shown because the person gave one.
type updateSession struct {
	models.Tool

	titleByPerson func(models.SessionID) bool
}

// titleNotShown is added to the answer of an accepted report whose title is
// not shown.
const titleNotShown = " The person named this conversation, so your title is not shown."

// Execute implements models.Tool.
func (t updateSession) Execute(ctx context.Context, use models.ToolUse, progress models.ToolProgressFunc) (models.ToolResult, error) {
	result, err := t.Tool.Execute(ctx, use, progress)
	if err != nil || result.Status != models.ToolResultStatusOK {
		return result, err
	}
	var update contract.SessionUpdate
	if json.Unmarshal(use.Arguments, &update) == nil && update.Title != "" && t.titleByPerson(use.SessionID) {
		return ok(noted(update.Steps)+titleNotShown, nil), nil
	}
	return result, nil
}

// checkUpdate is why a report is refused, or empty when it is accepted.
func checkUpdate(update contract.SessionUpdate) string {
	if strings.TrimSpace(update.Title) == "" && strings.TrimSpace(update.Status) == "" && update.Steps == nil {
		return "Give at least one of title, status or steps."
	}
	if n := utf8.RuneCountInString(update.Title); n > maxTitleChars {
		return fmt.Sprintf("The title has %d characters; keep it to %d.", n, maxTitleChars)
	}
	if len(update.Steps) > maxSteps {
		return fmt.Sprintf("There are %d steps; give at most %d.", len(update.Steps), maxSteps)
	}
	return checkSteps(update.Steps)
}

// checkSteps is why a list of steps is refused, or empty.
func checkSteps(steps []contract.Step) string {
	inProgress := 0
	for i, step := range steps {
		if strings.TrimSpace(step.Label) == "" {
			return fmt.Sprintf("Step %d has no label.", i+1)
		}
		switch step.State {
		case contract.StepPending, contract.StepDone, contract.StepBlocked:
		case contract.StepInProgress:
			inProgress++
		default:
			return fmt.Sprintf("Step %d has the state %q; use pending, in_progress, done or blocked.", i+1, step.State)
		}
	}
	if inProgress > 1 {
		return fmt.Sprintf("%d steps are in_progress; only one may be.", inProgress)
	}
	return ""
}

// noted is the one line that answers an accepted report.
func noted(steps []contract.Step) string {
	if len(steps) == 0 {
		return "Noted."
	}
	done := 0
	for _, step := range steps {
		if step.State == contract.StepDone {
			done++
		}
	}
	return fmt.Sprintf("Noted: %d of %d steps done.", done, len(steps))
}

// failed is a result the model reads as a refusal.
func failed(reason string) models.ToolResult {
	return models.ToolResult{Status: models.ToolResultStatusFailed, SafeError: reason}
}

// ok is a successful result holding text.
func ok(text string, metadata map[string]string) models.ToolResult {
	return models.ToolResult{Status: models.ToolResultStatusOK, Metadata: metadata,
		Content: []models.ContentPart{{Kind: models.ContentKindText, Text: text}}}
}
