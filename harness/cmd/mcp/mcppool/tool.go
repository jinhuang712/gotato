package mcppool

import (
	"context"
	"fmt"

	"github.com/jinhuang712/gotato/adapters/mcp"
	"github.com/jinhuang712/gotato/models"
)

// tool is one tool of a server, as a listing of set gave it. A call counts as
// one in flight, so the server does not stop under it.
type tool struct {
	models.Tool

	server *server
	set    *mcp.ToolSet
}

// Execute implements models.Tool.
func (t *tool) Execute(ctx context.Context, use models.ToolUse, progress models.ToolProgressFunc) (models.ToolResult, error) {
	set, err := t.server.begin()
	if err != nil {
		return models.ToolResult{}, err
	}
	defer t.server.end()
	// [SECURITY] a server that stopped and started may have another tool under this name, which nobody allowed. One a Run holds does not stop.
	if set != t.set {
		return models.ToolResult{}, fmt.Errorf("mcp %s: the server stopped since the tool %s was listed", t.server.def.Name, t.Spec().ID)
	}
	return t.Tool.Execute(ctx, use, progress)
}
