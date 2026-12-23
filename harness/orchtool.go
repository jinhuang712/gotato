package harness

import (
	"context"
	"encoding/json"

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
