package mcppool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/jinhuang712/gotato/adapters/mcp"
	"github.com/jinhuang712/gotato/models"
)

// tool is one tool of a server. A call executes the exact listed handle while
// the connection stays alive, or re-resolves on reconnect while refusing any
// effect or input-schema drift from the spec checked at listing time.
type tool struct {
	server *server
	spec   models.ToolSpec
	set    *mcp.ToolSet
	inner  models.Tool
}

// Spec implements models.Tool.
func (t *tool) Spec() models.ToolSpec { return t.spec }

// Execute implements models.Tool.
func (t *tool) Execute(ctx context.Context, use models.ToolUse, progress models.ToolProgressFunc) (models.ToolResult, error) {
	s := t.server
	set, err := s.begin()
	if err != nil {
		return models.ToolResult{}, err
	}
	defer s.end()
	inner, err := s.resolveTool(ctx, set, t)
	if err != nil {
		return models.ToolResult{}, err
	}
	return inner.Execute(ctx, use, progress)
}

func (s *server) resolveTool(ctx context.Context, set *mcp.ToolSet, t *tool) (models.Tool, error) {
	if set == t.set && t.inner != nil {
		s.pool.mu.Lock()
		var listed models.Tool
		if s.listedFrom == set {
			listed = s.tools[t.spec.ID]
		}
		s.pool.mu.Unlock()
		if listed != nil {
			if err := checkToolDrift(s.def.Name, t.spec, listed.Spec()); err != nil {
				return nil, err
			}
		}
		return t.inner, nil
	}
	inner, err := s.toolOf(ctx, set, t.spec.ID)
	if err != nil {
		return nil, err
	}
	if err := checkToolDrift(s.def.Name, t.spec, inner.Spec()); err != nil {
		return nil, err
	}
	return inner, nil
}

func checkToolDrift(serverName string, listed, live models.ToolSpec) error {
	want, got := effectiveToolEffect(listed.Effect), effectiveToolEffect(live.Effect)
	if want != got {
		return fmt.Errorf("mcp %s: tool %s changed its effect from %s to %s since listing", serverName, listed.ID, want, got)
	}
	if !equalJSONSchema(listed.InputSchema, live.InputSchema) {
		return fmt.Errorf("mcp %s: tool %s changed its input schema since listing", serverName, listed.ID)
	}
	return nil
}

func effectiveToolEffect(e models.ToolEffect) models.ToolEffect {
	switch e {
	case models.ToolEffectRead, models.ToolEffectWriteLocal, models.ToolEffectWriteExternal:
		return e
	default:
		return models.ToolEffectDestructive
	}
}

func equalJSONSchema(a, b []byte) bool {
	a, b = bytes.TrimSpace(a), bytes.TrimSpace(b)
	if bytes.Equal(a, b) {
		return true
	}
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	var va, vb any
	if json.Unmarshal(a, &va) != nil || json.Unmarshal(b, &vb) != nil {
		return false
	}
	return reflect.DeepEqual(va, vb)
}

// toolOf is the adapter's tool of an ID on set, listed again when the server
// stopped and started since the Run listed it.
func (s *server) toolOf(ctx context.Context, set *mcp.ToolSet, id string) (models.Tool, error) {
	s.pool.mu.Lock()
	inner := s.tools[id]
	if s.listedFrom != set {
		inner = nil
	}
	s.pool.mu.Unlock()
	if inner != nil {
		return inner, nil
	}
	tools, err := s.list(ctx, set)
	if err != nil {
		return nil, err
	}
	for _, candidate := range tools {
		if candidate.Spec().ID == id {
			return candidate, nil
		}
	}
	return nil, fmt.Errorf("mcp %s: the server no longer lists the tool %s", s.def.Name, id)
}
