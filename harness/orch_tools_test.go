package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// The model learns how long a wait may last from the parameter alone, so what
// it says must be what the harness does.
func TestWaitingParametersStateTheirLimit(t *testing.T) {
	t.Parallel()
	h := new(Harness)
	for _, c := range []struct {
		tool  models.Tool
		param string
		limit time.Duration
	}{
		{h.sendTool(), "mode", sendWaitTimeout},
		{h.peekTool(), "follow", peekFollowWait},
	} {
		spec, limit := c.tool.Spec(), fmt.Sprintf("%.0fs", c.limit.Seconds())
		if got := paramDescription(t, spec, c.param); !strings.Contains(got, limit) {
			t.Errorf("%s of %s is described as %q, without its limit of %s", c.param, spec.ID, got, limit)
		}
	}
}

func paramDescription(t *testing.T, spec models.ToolSpec, param string) string {
	t.Helper()
	var schema struct {
		Properties map[string]struct {
			Description string `json:"description"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(spec.InputSchema, &schema); err != nil {
		t.Fatal(err)
	}
	return schema.Properties[param].Description
}

// Fresh and forked children send the caller's instruction and tools byte for
// byte, so they share its prompt cache. That instruction invites them to spawn,
// so their own prompt must say that they cannot.
func TestSpawnedSessionsShareTheCallersStaticPrefix(t *testing.T) {
	t.Parallel()
	reg := registry.New(registry.Config{GlobalDir: t.TempDir()})
	var mu sync.Mutex
	seen := map[string]models.ModelRequest{}
	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := lastUserText(req)
		for _, child := range []string{contract.SpawnContextFresh, contract.SpawnContextFork} {
			if strings.HasSuffix(user, "child-"+child) {
				mu.Lock()
				seen[child] = req
				mu.Unlock()
				return testkit.Text("done"), nil
			}
		}
		if lastIsToolResult(req) {
			return testkit.Text("done"), nil
		}
		mu.Lock()
		seen["caller"] = req
		mu.Unlock()
		return testkit.ToolCalls(
			models.ToolCall{ID: "fresh", ToolID: contract.ToolSpawn, Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "child-fresh"})},
			models.ToolCall{ID: "fork", ToolID: contract.ToolSpawn, Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "child-fork", Context: contract.SpawnContextFork})},
		), nil
	}, func(c *testConfig) { c.ContextBuilder = reg.ContextBuilder() })
	r.completes(r.create(t.TempDir()).ID, contract.Prompt{Text: "start"}, 1)

	mu.Lock()
	defer mu.Unlock()
	caller := seen["caller"]
	if !strings.Contains(caller.SystemInstructions, "<collaboration>") {
		t.Fatalf("the caller is not told how to collaborate:\n%s", caller.SystemInstructions)
	}
	for _, child := range []string{contract.SpawnContextFresh, contract.SpawnContextFork} {
		req := seen[child]
		if req.SystemInstructions != caller.SystemInstructions || string(marshalTools(t, req.Tools)) != string(marshalTools(t, caller.Tools)) {
			t.Errorf("the %s child's instruction or tools differ from its caller's", child)
		}
		if prompt := lastUserText(req); !strings.Contains(prompt, "cannot spawn") {
			t.Errorf("the %s child is not told that it cannot spawn:\n%s", child, prompt)
		}
	}
}
