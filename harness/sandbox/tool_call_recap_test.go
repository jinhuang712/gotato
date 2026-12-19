package sandbox

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// Every built-in tool offers the argument a Segment keeps as a call's tool call
// recap, under the name the runtime reads, and none requires it.
func TestEveryBuiltInToolTakesAToolCallRecap(t *testing.T) {
	schemas := map[string]func() (models.Tool, error){
		contract.ToolRead:      funcTool[contract.ReadArgs],
		contract.ToolWrite:     funcTool[contract.WriteArgs],
		contract.ToolEdit:      funcTool[contract.EditArgs],
		contract.ToolBash:      funcTool[contract.BashArgs],
		contract.ToolView:      funcTool[contract.ViewArgs],
		contract.ToolWebSearch: funcTool[contract.WebSearchArgs],
		contract.ToolWebFetch:  funcTool[contract.WebFetchArgs],
		contract.ToolLoadSkill: funcTool[contract.LoadSkillArgs],
		contract.ToolMCPSearch: funcTool[contract.MCPSearchArgs],
		contract.ToolCallTool:  funcTool[contract.CallToolArgs],
	}
	for id, derive := range schemas {
		tool, err := derive()
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		}
		if err := json.Unmarshal(tool.Spec().InputSchema, &schema); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if _, ok := schema.Properties[core.ToolCallRecapArgument]; !ok {
			t.Errorf("%s offers no %s: %s", id, core.ToolCallRecapArgument, tool.Spec().InputSchema)
		}
		if slices.Contains(schema.Required, core.ToolCallRecapArgument) {
			t.Errorf("%s requires a tool call recap: %v", id, schema.Required)
		}
	}
}

// funcTool derives a tool from In, as the built-in tools derive their schemas.
func funcTool[In any]() (models.Tool, error) {
	return models.NewFuncTool("t", "", func(context.Context, In) (string, error) { return "", nil })
}

// A call that carries a tool call recap runs as one without.
func TestACallWithAToolCallRecapRunsAsBefore(t *testing.T) {
	s, _ := newTestSandbox(t)
	args := contract.BashArgs{ToolCallRecap: "say hello", Command: "echo hello"}
	r := call(t, s, contract.ToolBash, args)
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := textOf(r); got != "hello\n" {
		t.Fatalf("text = %q", got)
	}
}
