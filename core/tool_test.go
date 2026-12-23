package core_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

func TestToolWithEffectSetsSpecAndKeepsBehavior(t *testing.T) {
	t.Parallel()
	inner := testkit.NewFakeTool("fs.read", "contents")
	tool := models.ToolWithEffect(inner, models.ToolEffectRead)
	if got := tool.Spec(); got.Effect != models.ToolEffectRead || got.ID != "fs.read" {
		t.Fatalf("Spec = %+v", got)
	}
	res, err := tool.Execute(context.Background(), models.ToolUse{}, nil)
	if err != nil || inner.Calls() != 1 || models.TextOf(models.Message{Parts: res.Content}) != "contents" {
		t.Fatalf("Execute = %+v, %v, calls %d", res, err, inner.Calls())
	}
}

func TestUnknownEffectIsRejected(t *testing.T) {
	t.Parallel()
	tool := models.ToolWithEffect(testkit.NewFakeTool("x", "ok"), models.ToolEffect("mutate"))
	_, err := core.NewSession(context.Background(), core.WithModel(testkit.NewFakeModel()), core.WithTools(tool))
	if !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("NewSession with an unknown effect = %v, want CodeInvalidArgument", err)
	}
}

// ceiling blocks every call above its effect.
type ceiling struct {
	max  models.ToolEffect
	seen []models.ToolEffect
}

func (c *ceiling) Before(_ context.Context, use models.ToolUse) (core.PreToolDecision, error) {
	c.seen = append(c.seen, use.Effect)
	if !use.Effect.Within(c.max) {
		return core.PreToolDecision{Block: true, Reason: "above the effect ceiling"}, nil
	}
	return core.PreToolDecision{}, nil
}

func TestPreToolUseSeesEffect(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	read := testkit.NewFakeTool("read", "ok")
	push := testkit.NewFakeTool("push", "pushed")
	model := testkit.NewFakeModel(
		testkit.ToolCalls(models.ToolCall{ID: "c1", ToolID: "read", Arguments: []byte(`{}`)},
			models.ToolCall{ID: "c2", ToolID: "push", Arguments: []byte(`{}`)}),
		testkit.Text("done"),
	)
	policy := &ceiling{max: models.ToolEffectWriteLocal}
	agent, err := core.NewSession(context.Background(), core.WithModel(model),
		core.WithTools(models.ToolWithEffect(read, models.ToolEffectRead), models.ToolWithEffect(push, models.ToolEffectWriteExternal)),
		core.WithExtension(policy))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(ctx) }()
	if _, err := agent.Prompt(ctx, models.UserMessage("go")); err != nil {
		t.Fatal(err)
	}
	if len(policy.seen) != 2 || policy.seen[0] != models.ToolEffectRead || policy.seen[1] != models.ToolEffectWriteExternal {
		t.Fatalf("effects seen by PreToolUse = %v", policy.seen)
	}
	if read.Calls() != 1 || push.Calls() != 0 {
		t.Fatalf("calls: read %d, push %d; want 1, 0", read.Calls(), push.Calls())
	}
}

// effectLevels is every Effect a tool can declare, the empty one included.
var effectLevels = []models.ToolEffect{models.ToolEffectRead, models.ToolEffectWriteLocal, models.ToolEffectWriteExternal, models.ToolEffectDestructive, models.ToolEffectUnspecified}

func effectToolID(effect models.ToolEffect) string {
	if effect == models.ToolEffectUnspecified {
		return "unspecified"
	}
	return string(effect)
}

func specIDs(specs []models.ToolSpec) []string {
	ids := make([]string, 0, len(specs))
	for _, spec := range specs {
		ids = append(ids, spec.ID)
	}
	return ids
}

// toolResultsByCall maps each tool result in a request to its call.
func toolResultsByCall(request models.ModelRequest) map[models.ToolCallID]models.ToolResult {
	out := map[models.ToolCallID]models.ToolResult{}
	for _, msg := range request.Messages {
		if msg.ToolResult != nil {
			out[msg.ToolResult.CallID] = *msg.ToolResult
		}
	}
	return out
}

// TestEffectCapHidesToolsAboveIt holds the Effect cap: Agents with every cap
// get a tool at every Effect level, and the model calls all of them by name. A
// tool above the cap is in no request and no listing, its code never runs, and
// its call fails as a call to a tool this Session does not allow, which does
// not name it as available.
func TestEffectCapHidesToolsAboveIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, ceiling := range []models.ToolEffect{models.ToolEffectRead, models.ToolEffectWriteLocal, models.ToolEffectWriteExternal, models.ToolEffectDestructive} {
		t.Run(string(ceiling), func(t *testing.T) {
			fakes := map[models.ToolEffect]*testkit.FakeTool{}
			var tools []models.Tool
			var calls []models.ToolCall
			var want []string
			for _, effect := range effectLevels {
				id := effectToolID(effect)
				fakes[effect] = testkit.NewFakeTool(id, "ran "+id)
				tools = append(tools, models.ToolWithEffect(fakes[effect], effect))
				calls = append(calls, models.ToolCall{ID: models.ToolCallID("call-" + id), ToolID: id, Arguments: []byte(`{}`)})
				if effect.Within(ceiling) {
					want = append(want, id)
				}
			}
			slices.Sort(want)
			model := testkit.NewFakeModel(testkit.ToolCalls(calls...), testkit.Text("done"))
			agent, err := core.NewSession(context.Background(), core.WithModel(model), core.WithTools(tools...), core.WithMaxEffect(ceiling))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = agent.Close(ctx) }()
			if got := specIDs(agent.Tools()); !slices.Equal(got, want) {
				t.Fatalf("Tools() = %v, want %v", got, want)
			}
			inspection, err := agent.InspectContext(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if got := specIDs(inspection.Request.Tools); !slices.Equal(got, want) {
				t.Fatalf("inspected request tools = %v, want %v", got, want)
			}
			result, err := agent.Prompt(ctx, models.UserMessage("call every tool"))
			if err != nil || result.Status != core.RunStatusCompleted {
				t.Fatalf("Prompt = %+v, %v", result, err)
			}
			requests := model.Requests()
			if len(requests) != 2 {
				t.Fatalf("model calls = %d, want 2", len(requests))
			}
			for _, request := range requests {
				if got := specIDs(request.Tools); !slices.Equal(got, want) {
					t.Fatalf("request tools = %v, want %v", got, want)
				}
			}
			results := toolResultsByCall(requests[1])
			for _, effect := range effectLevels {
				id := effectToolID(effect)
				res := results[models.ToolCallID("call-"+id)]
				if effect.Within(ceiling) {
					if fakes[effect].Calls() != 1 || res.Status != models.ToolResultStatusOK {
						t.Errorf("%s within %s: calls %d, result %+v", id, ceiling, fakes[effect].Calls(), res)
					}
					continue
				}
				if fakes[effect].Calls() != 0 {
					t.Errorf("%s above %s ran %d times", id, ceiling, fakes[effect].Calls())
				}
				_, available, found := strings.Cut(res.SafeError, "available tools:")
				if res.Status != models.ToolResultStatusFailed || res.Executed || !strings.Contains(res.SafeError, "not allowed in this Session") || !found {
					t.Errorf("%s above %s: result %+v, want a failed not-allowed result", id, ceiling, res)
				}
				if strings.Contains(available, id) {
					t.Errorf("%s above %s: the result lists it as available: %q", id, ceiling, res.SafeError)
				}
			}
		})
	}
}

// opsToolSet is a ToolSet whose tools the test chooses.
type opsToolSet struct{ tools []models.Tool }

func (s opsToolSet) Spec() models.ToolSetSpec                     { return models.ToolSetSpec{Name: "ops"} }
func (s opsToolSet) Tools(context.Context) ([]models.Tool, error) { return s.tools, nil }

func TestEffectCapKeepsAToolOfAToolSetOutOfTheIndex(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	lookup := testkit.NewFakeTool("lookup", "found")
	push := testkit.NewFakeTool("push", "pushed")
	set := opsToolSet{tools: []models.Tool{models.ToolWithEffect(lookup, models.ToolEffectRead), models.ToolWithEffect(push, models.ToolEffectWriteExternal)}}
	model := testkit.NewFakeModel(
		testkit.ToolCalls(
			models.ToolCall{ID: "name", ToolID: models.PickToolName, Arguments: []byte(`{"query":"ops.lookup"}`)},
			models.ToolCall{ID: "hidden", ToolID: models.PickToolName, Arguments: []byte(`{"query":"ops.push"}`)},
			models.ToolCall{ID: "words", ToolID: models.PickToolName, Arguments: []byte(`{"query":"push"}`)}),
		testkit.ToolCalls(models.ToolCall{ID: "b", ToolID: "ops.lookup", Arguments: []byte(`{}`)},
			models.ToolCall{ID: "c", ToolID: "ops.push", Arguments: []byte(`{}`)}),
		testkit.Text("done"),
	)
	agent, err := core.NewSession(context.Background(), core.WithModel(model), core.WithToolSet(set), core.WithMaxEffect(models.ToolEffectRead))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(ctx) }()
	if _, err := agent.Prompt(ctx, models.UserMessage("go")); err != nil {
		t.Fatal(err)
	}
	requests := model.Requests()
	if len(requests) != 3 {
		t.Fatalf("model calls = %d, want 3", len(requests))
	}
	// pick and call declare read, so even the lowest cap keeps them.
	want := []string{models.CallToolName, models.PickToolName}
	if got := specIDs(requests[0].Tools); !slices.Equal(got, want) {
		t.Fatalf("first request tools = %v, want %v", got, want)
	}
	catalog := requests[0].Tools[1].Description
	if !strings.Contains(catalog, "ops.lookup") || strings.Contains(catalog, "ops.push") {
		t.Fatalf("the catalog = %q, want ops.lookup and not ops.push", catalog)
	}
	// The cap comes first: the tool is not found by name or by query.
	results := testkit.ToolResults(requests[1])
	if len(results) != 3 {
		t.Fatalf("pick results = %v, want three", results)
	}
	if !strings.HasPrefix(results[0], `{"name":"ops.lookup"`) || strings.Contains(results[1], `"name":"ops.push"`) || results[2] != "Nothing matches: push." {
		t.Fatalf("pick results = %q", results)
	}
	if got := specIDs(requests[1].Tools); !slices.Equal(got, want) {
		t.Fatalf("tools after the picks = %v, want %v", got, want)
	}
	if lookup.Calls() != 1 || push.Calls() != 0 {
		t.Fatalf("calls: lookup %d, push %d; want 1, 0", lookup.Calls(), push.Calls())
	}
	if res := toolResultsByCall(requests[2])["c"]; res.Status != models.ToolResultStatusFailed || !strings.Contains(res.SafeError, "not allowed in this Session") {
		t.Fatalf("hidden ToolSet tool result = %+v", res)
	}
}

func TestNoEffectCapOffersEveryTool(t *testing.T) {
	t.Parallel()
	var tools []models.Tool
	var want []string
	for _, effect := range effectLevels {
		tools = append(tools, models.ToolWithEffect(testkit.NewFakeTool(effectToolID(effect), "ok"), effect))
		want = append(want, effectToolID(effect))
	}
	slices.Sort(want)
	for _, extra := range [][]core.SessionOption{nil, {core.WithMaxEffect(models.ToolEffectUnspecified)}} {
		options := append([]core.SessionOption{core.WithModel(testkit.NewFakeModel()), core.WithTools(tools...)}, extra...)
		agent, err := core.NewSession(context.Background(), options...)
		if err != nil {
			t.Fatal(err)
		}
		if got := specIDs(agent.Tools()); !slices.Equal(got, want) {
			t.Errorf("Tools() = %v, want %v", got, want)
		}
		_ = agent.Close(context.Background())
	}
}

func TestWithMaxEffectRejectsAnUnknownEffect(t *testing.T) {
	t.Parallel()
	_, err := core.NewSession(context.Background(), core.WithModel(testkit.NewFakeModel()), core.WithMaxEffect("mutate"))
	if !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("WithMaxEffect(mutate) = %v, want CodeInvalidArgument", err)
	}
}

// A call to a tool the Effect cap hides says that the tool exists but this
// Session does not allow it, and keeps the tool_resolution_failure code. A
// name that no tool carries stays an unknown tool.
func TestEffectCapRefusalNamesTheCap(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	danger := testkit.NewFakeTool("delete_file", "deleted")
	model := testkit.NewFakeModel(
		testkit.ToolCalls(
			models.ToolCall{ID: "capped", ToolID: "delete_file", Arguments: []byte(`{}`)},
			models.ToolCall{ID: "typo", ToolID: "delete_fiel", Arguments: []byte(`{}`)},
		),
		testkit.Text("done"),
	)
	agent, err := core.NewSession(context.Background(), core.WithModel(model),
		core.WithTools(models.ToolWithEffect(danger, models.ToolEffectDestructive)),
		core.WithMaxEffect(models.ToolEffectRead))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(ctx) }()
	if result, err := agent.Prompt(ctx, models.UserMessage("go")); err != nil || result.Status != core.RunStatusCompleted {
		t.Fatalf("Prompt = %+v, %v", result, err)
	}
	results := toolResultsByCall(model.Requests()[1])
	capped, typo := results["capped"], results["typo"]
	if capped.Status != models.ToolResultStatusFailed || capped.Executed || danger.Calls() != 0 {
		t.Fatalf("capped result = %+v, calls %d", capped, danger.Calls())
	}
	if !strings.Contains(capped.SafeError, string(models.CodeToolResolutionFailure)) ||
		!strings.Contains(capped.SafeError, "not allowed in this Session") || strings.Contains(capped.SafeError, "unknown tool") {
		t.Errorf("capped SafeError = %q, want the code and that the tool is not allowed here", capped.SafeError)
	}
	if !strings.Contains(typo.SafeError, "unknown tool") {
		t.Errorf("typo SafeError = %q, want an unknown tool", typo.SafeError)
	}
}
