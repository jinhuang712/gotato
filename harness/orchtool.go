package harness

import (
	"context"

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
