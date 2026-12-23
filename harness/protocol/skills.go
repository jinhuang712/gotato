package protocol

import (
	"context"
	"encoding/json"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/tool"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/models"
)

// skillTool gives the text of one skill. The model runs it with call before it
// follows the skill.
type skillTool struct {
	spec models.ToolSpec
	name string
	body string
}

// Skills returns a tool for each skill of the snapshot a Session's Run pinned,
// named "skill.<name>", so pick finds a skill as it finds any tool. snap may be
// nil.
func Skills(snap *registry.Snapshot) []models.Tool {
	if snap == nil {
		return nil
	}
	out := make([]models.Tool, 0, len(snap.Skills))
	for _, skill := range snap.Skills {
		body, err := snap.SkillBody(skill.Name)
		if err != nil {
			continue
		}
		id := contract.SkillTool(skill.Name)
		out = append(out, skillTool{name: skill.Name, body: body, spec: models.ToolSpec{
			ID: id, Name: id, Description: "Load a skill's instructions. " + skill.Description,
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
			Effect:      models.ToolEffectRead,
		}})
	}
	return out
}

// Spec implements models.Tool.
func (t skillTool) Spec() models.ToolSpec { return t.spec }

// Execute implements models.Tool.
func (t skillTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	return tool.OK(t.body, map[string]string{contract.MetaSkill: t.name}), nil
}

var _ models.Tool = skillTool{}
