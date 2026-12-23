// Package protocol holds the harness's protocol tools: update_session, through
// which an Agent reports its semantic state, remember, which proposes a rule,
// and one for each skill, which gives the skill's text. None touches the
// workspace.
package protocol

import (
	"context"

	"github.com/jinhuang712/gotato/harness/internal/tool"
	"github.com/jinhuang712/gotato/models"
)

// sessionTool is a tool whose answer depends on the Session that calls it, which
// the function of a models.NewFuncTool is not given.
type sessionTool[In any] struct {
	spec models.ToolSpec
	run  func(ctx context.Context, session models.SessionID, in In) models.ToolResult
}

// newSessionTool returns a tool that runs run with its arguments read as In,
// whose fields describe them.
func newSessionTool[In any](name, description string, effect models.ToolEffect, run func(ctx context.Context, session models.SessionID, in In) models.ToolResult) models.Tool {
	return sessionTool[In]{spec: tool.Spec[In](name, description, effect), run: run}
}

// Spec implements models.Tool.
func (t sessionTool[In]) Spec() models.ToolSpec { return t.spec }

// Execute implements models.Tool.
func (t sessionTool[In]) Execute(ctx context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	var in In
	if failure := tool.Decode(use, &in); failure != "" {
		return failed(failure), nil
	}
	return t.run(ctx, use.SessionID, in), nil
}

// failed is a result the model reads as a refusal.
func failed(reason string) models.ToolResult {
	return models.ToolResult{Status: models.ToolResultStatusFailed, SafeError: reason}
}

var _ models.Tool = sessionTool[struct{}]{}
