package harness

import (
	"context"
	"fmt"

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

// toolSpec is the spec of a tool whose work the Harness does, with the schema
// of its arguments from their type.
func toolSpec[Args any](id, description string, effect models.ToolEffect) models.ToolSpec {
	tool, err := models.NewFuncTool(id, description, func(context.Context, Args) (string, error) { return "", nil })
	if err != nil {
		panic(fmt.Sprintf("harness: build %s: %v", id, err))
	}
	spec := tool.Spec()
	spec.Effect = effect
	return spec
}
