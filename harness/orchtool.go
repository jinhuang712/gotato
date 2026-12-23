package harness

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// proxyTool is a tool whose work the Harness does.
type proxyTool struct {
	spec models.ToolSpec
	run  func(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error)
}

func (p *proxyTool) Spec() models.ToolSpec { return p.spec }

func (p *proxyTool) Execute(ctx context.Context, use models.ToolUse, progress models.ToolProgressFunc) (models.ToolResult, error) {
	return p.run(ctx, use, progress)
}

// textToolResult is a Tool Result that says text, with meta for the Clients.
func textToolResult(text string, meta map[string]string) models.ToolResult {
	return models.ToolResult{
		Status:   models.ToolResultStatusOK,
		Metadata: meta,
		Content:  []models.ContentPart{{Kind: models.ContentKindText, Text: text}},
	}
}

func failedToolResult(why string) models.ToolResult {
	return models.ToolResult{Status: models.ToolResultStatusFailed, SafeError: strings.TrimSpace(why)}
}

// subagentCall reads the arguments of a call to one of the tools that reach
// other Sessions, or says why it is refused. action is what the Harness cannot
// do while it shuts down.
func subagentCall[Args any](h *Harness, use models.ToolUse, tool, action string) (args Args, refusal string) {
	if h.isDraining() {
		return args, "Cannot " + action + ": the daemon is shutting down."
	}
	off, err := h.SubagentsDisabled(use.SessionID)
	if err != nil {
		return args, "Cannot read this session: " + err.Error()
	}
	if off {
		return args, "Subagents are disabled for this session."
	}
	if err := json.Unmarshal(use.Arguments, &args); err != nil {
		return args, "Invalid " + tool + " arguments: " + err.Error()
	}
	return args, ""
}
