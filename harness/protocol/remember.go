package protocol

import (
	"context"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/tool"
	"github.com/jinhuang712/gotato/models"
)

const rememberDescription = "Propose creating, updating, or disabling a durable Gotato behavioral rule. " +
	"Proposals are queued for the user to review and approve without blocking this conversation."

// RememberProposer queues a rule change proposal for the calling Session and
// returns a short confirmation message for the model.
type RememberProposer func(ctx context.Context, session models.SessionID, args contract.RememberArgs) (string, error)

// Remember returns the experimental non-blocking remember tool backed by propose.
func Remember(propose RememberProposer) models.Tool {
	return newSessionTool(contract.ToolRemember, rememberDescription, models.ToolEffectWriteLocal,
		func(ctx context.Context, session models.SessionID, args contract.RememberArgs) models.ToolResult {
			reply, err := propose(ctx, session, args)
			if err != nil {
				return failed(err.Error())
			}
			return tool.OK(reply, nil)
		})
}
