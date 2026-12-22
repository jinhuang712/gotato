package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

const controlDescription = "Pause, resume, terminate or detach a Session you started as a wait or notify helper. " +
	"It returns at once and never waits for that Session."

// errPausedByUser refuses an Agent what would undo a person's pause.
var errPausedByUser = models.ErrorOf(models.CodeInvalidState, "harness: the user paused it, and only the user can resume it")

// controlTool builds the Harness's tool that controls a helper.
func (h *Harness) controlTool() models.Tool {
	schema, err := models.NewFuncTool(contract.ToolControl, controlDescription,
		func(context.Context, contract.ControlArgs) (string, error) { return "", nil })
	if err != nil {
		panic(fmt.Sprintf("harness: build %s: %v", contract.ToolControl, err))
	}
	spec := schema.Spec()
	spec.Effect = models.ToolEffectDestructive
	// Calls of one reply take effect in the order it wrote them.
	spec.Sequential = true
	return &proxyTool{spec: spec, run: h.runControl}
}

func (h *Harness) runControl(ctx context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	if h.isDraining() {
		return failedToolResult("Cannot control a session: the daemon is shutting down."), nil
	}
	if h.SubagentsDisabled(use.SessionID) {
		return failedToolResult("Subagents are disabled for this session."), nil
	}
	var args contract.ControlArgs
	if err := json.Unmarshal(use.Arguments, &args); err != nil {
		return failedToolResult("Invalid control arguments: " + err.Error()), nil
	}
	child := strings.TrimSpace(args.SessionID)
	if child == "" {
		return failedToolResult("session_id is required."), nil
	}
	text, err := h.control(ctx, string(use.SessionID), child, args.Action)
	if err != nil {
		return failedToolResult(fmt.Sprintf("Cannot control session %s: %v.", child, err)), nil
	}
	return models.ToolResult{
		Status:   models.ToolResultStatusOK,
		Metadata: map[string]string{contract.MetaTarget: child},
		Content:  []models.ContentPart{{Kind: models.ContentKindText, Text: text}},
	}, nil
}

// control does action to the helper childID of the Session parentID, and says
// what came of it. A refusal changes nothing.
func (h *Harness) control(ctx context.Context, parentID, childID, action string) (string, error) {
	if action == contract.ControlDetach {
		return fmt.Sprintf("Session %s is independent now. It goes on and does not report back.", childID), h.detachHelper(ctx, parentID, childID)
	}
	// [CONCURRENCY] a detach holds this lock too, so no helper is paused by a parent it has just left.
	defer h.orch.reporting.lock(childID)()
	if err := h.checkHelper(ctx, parentID, childID); err != nil {
		return "", err
	}
	switch action {
	case contract.ControlPause:
		return h.pauseHelper(ctx, parentID, childID)
	case contract.ControlResume:
		return h.resumeHelper(ctx, childID)
	case contract.ControlTerminate:
		return h.terminateHelper(ctx, childID)
	}
	return "", models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("harness: invalid action %q; use pause, resume, terminate, or detach", action))
}

func (h *Harness) pauseHelper(ctx context.Context, parentID, childID string) (string, error) {
	if h.orch.waits.awaitsSpawn(childID) {
		// [LIVENESS] its parent waits inside that call and could never resume it.
		return "", models.ErrorOf(models.CodeBusy, fmt.Sprintf("harness: the spawn call that started session %s still waits for it", childID))
	}
	text := fmt.Sprintf("Pausing session %s: it finishes what is in flight and then waits, until you resume it or your own work ends.", childID)
	_, err := h.pause(ctx, agentHold(childID), childID, parentID)
	return text, err
}

func (h *Harness) resumeHelper(ctx context.Context, childID string) (string, error) {
	lifted, err := h.lift(ctx, agentHold(childID))
	if err != nil {
		return "", err
	}
	_, byPerson := h.pauses.holding(childID)
	switch {
	case lifted && byPerson:
		return fmt.Sprintf("Your pause of session %s is lifted, but the user paused it too: it waits until the user resumes it.", childID), nil
	case byPerson:
		return "", errPausedByUser
	case lifted:
		return fmt.Sprintf("Session %s goes on from where it waited.", childID), nil
	}
	return fmt.Sprintf("Session %s is not paused.", childID), nil
}

// terminateHelper ends the Run of a helper as an Agent does: unlike a person's
// stop, a later message starts the Session again.
func (h *Harness) terminateHelper(ctx context.Context, childID string) (string, error) {
	if _, byPerson := h.pauses.holding(childID); byPerson {
		// [CONTRACT] a send after it would start the Session again, past the person's pause.
		return "", errPausedByUser
	}
	if err := h.runner.AbortSession(ctx, childID); err != nil {
		return "", err
	}
	// [LIVENESS] the Run that would reply ends here, so its askers do not sit out the timeout.
	h.orch.waits.abandon(childID, "that session was terminated")
	return fmt.Sprintf("Terminated the current work of session %s. It keeps its history, and a send can start it again.", childID), nil
}
