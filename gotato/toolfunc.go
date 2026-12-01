package gotato

import (
	"context"

	"github.com/jinhuang712/gotato/core"
)

// NewFuncTool exposes an ordinary Go function as a Tool. The input type must be
// a struct; its exported fields become the JSON Schema properties Core
// validates before the executor runs. core.NewFuncTool says how a field
// becomes a property.
func NewFuncTool[In any, Out any](name, description string, fn func(context.Context, In) (Out, error)) (core.Tool, error) {
	return core.NewFuncTool(name, description, fn)
}

// NewFuncToolWithProgress is NewFuncTool for a function that reports bounded
// progress while it runs.
func NewFuncToolWithProgress[In any, Out any](name, description string, fn func(context.Context, In, core.ToolProgressFunc) (Out, error)) (core.Tool, error) {
	return core.NewFuncToolWithProgress(name, description, fn)
}

// ToolWithEffect returns tool with its spec's Effect set to effect. It suits
// tools built by NewFuncTool and tools from sources that leave Effect unset.
func ToolWithEffect(tool core.Tool, effect core.ToolEffect) core.Tool {
	return core.ToolWithEffect(tool, effect)
}
