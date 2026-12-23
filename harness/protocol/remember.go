package protocol

import (
	"context"
	"encoding/json"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/tool"
	"github.com/jinhuang712/gotato/models"
)

const rememberDescription = "Propose creating, updating, or disabling a durable Gotato behavioral rule. " +
	"Proposals are queued for the user to review and approve without blocking this conversation."

// RememberProposer queues a rule change proposal for the calling Session and
// returns a short confirmation message for the model.
type RememberProposer func(ctx context.Context, session models.SessionID, args contract.RememberArgs) (string, error)

type rememberTool struct{ propose RememberProposer }

var rememberSpec = tool.Spec[contract.RememberArgs](contract.ToolRemember, rememberDescription, models.ToolEffectWriteLocal)

// Remember returns the experimental non-blocking remember tool backed by propose.
func Remember(propose RememberProposer) models.Tool {
	return &rememberTool{propose: propose}
}

// Spec implements models.Tool.
func (*rememberTool) Spec() models.ToolSpec { return rememberSpec }

// Execute implements models.Tool.
func (t *rememberTool) Execute(ctx context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	var args contract.RememberArgs
	if err := json.Unmarshal(use.Arguments, &args); err != nil {
		return failed("The arguments are not valid JSON for remember."), nil
	}
	if t.propose == nil {
		return failed("The experimental remember tool is not available."), nil
	}
	reply, err := t.propose(ctx, use.SessionID, args)
	if err != nil {
		return failed(err.Error()), nil
	}
	return tool.OK(reply, nil), nil
}

var _ models.Tool = (*rememberTool)(nil)
