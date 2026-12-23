package mcp_test

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"testing"

	gmcp "github.com/jinhuang712/gotato/adapters/mcp"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func toolIDs(t *testing.T, set *gmcp.ToolSet) []string {
	t.Helper()
	var ids []string
	for id := range specs(t, set) {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// A full Run: the model searches for a tool of the MCP server, calls it, and
// reads the result.
func TestARunCallsAnMCPToolThroughSearch(t *testing.T) {
	t.Parallel()
	for _, tc := range allTransports {
		t.Run(tc.name, func(t *testing.T) {
			set := newSet(t, tc.make(t, newServer()))
			model := testkit.NewFakeModel(
				testkit.ToolCalls(models.ToolCall{ID: "s1", ToolID: models.PickToolName, Arguments: []byte(`{"query":"look up an order"}`)}),
				testkit.ToolCalls(models.ToolCall{ID: "c1", ToolID: models.CallToolName, Arguments: []byte(`{"name":"crm.get_order","parameters":{"id":"1"}}`)}),
				testkit.Text("the order is 1"),
			)
			session, err := core.NewSession(context.Background(), core.WithModel(model), core.WithFoldedToolSet(set), core.WithMaxEffect(models.ToolEffectRead))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = session.Close(context.Background()) }()
			result, err := session.Prompt(context.Background(), models.UserMessage("what is order 1?"))
			if err != nil {
				t.Fatal(err)
			}
			if result.Status != core.RunStatusCompleted {
				t.Fatalf("status = %s", result.Status)
			}
			requests := model.Requests()
			if len(requests) != 3 {
				t.Fatalf("model calls = %d", len(requests))
			}
			var found string
			for _, message := range requests[1].Messages {
				if message.ToolResult != nil && message.ToolResult.CallID == "s1" {
					found = models.TextOf(message)
				}
			}
			if !strings.Contains(found, `"name":"crm.get_order"`) {
				t.Fatalf("pick did not return the tool: %s", found)
			}
			// The Effect cap hides what annotations make write or destructive.
			for _, hidden := range []string{"crm.send_mail", "crm.delete_all", "crm.bare"} {
				if strings.Contains(found, hidden) {
					t.Fatalf("pick finds %s under a read cap: %s", hidden, found)
				}
			}
			var output string
			for _, message := range requests[2].Messages {
				if message.ToolResult != nil && message.ToolResult.CallID == "c1" {
					output = models.TextOf(message)
				}
			}
			if output != "order 1" {
				t.Fatalf("tool result = %q", output)
			}
		})
	}
}

func TestNewToolSetRefusesABadName(t *testing.T) {
	if _, err := gmcp.NewToolSet("a.b", gmcp.StdioCommand(func() *exec.Cmd { return exec.Command("x") })); err == nil {
		t.Fatal("a dotted name was accepted")
	}
	if _, err := gmcp.NewToolSet("", gmcp.StdioCommand(func() *exec.Cmd { return exec.Command("x") })); err == nil {
		t.Fatal("an empty name was accepted")
	}
	if _, err := gmcp.NewToolSet("a", gmcp.StdioCommand(func() *exec.Cmd { return exec.Command("x") }), gmcp.WithToolEffect("t", "bogus")); err == nil {
		t.Fatal("an unknown Effect was accepted")
	}
}

// A server that lists a tool twice, or one with a blank name, loses only that
// entry: the core refuses a ToolSet with a duplicate Tool ID whole, so the
// adapter leaves the bad entries out and reports them with Skipped.
func TestABadEntryInTheToolListLosesOnlyThatEntry(t *testing.T) {
	server := sdk.NewServer(&sdk.Implementation{Name: "s", Version: "1"}, nil)
	schema := map[string]any{"type": "object", "properties": map[string]any{}}
	for _, name := range []string{"a", "b"} {
		server.AddTool(&sdk.Tool{Name: name, InputSchema: schema}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return textResult(name), nil
		})
	}
	server.AddReceivingMiddleware(func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			result, err := next(ctx, method, req)
			if list, ok := result.(*sdk.ListToolsResult); ok && err == nil {
				list.Tools = append(list.Tools, list.Tools[0], &sdk.Tool{Name: " ", InputSchema: schema})
			}
			return result, err
		}
	})
	set, err := gmcp.NewToolSet("srv", inMemory(t, server))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = set.Close() }()
	model := testkit.NewFakeModel(testkit.Text("ok"))
	s, err := core.NewSession(context.Background(), core.WithModel(model), core.WithFoldedToolSet(set))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(context.Background()) }()
	if _, err := s.Prompt(context.Background(), models.UserMessage("hi")); err != nil {
		t.Fatal(err)
	}
	// With a good tool in the catalog the model is offered pick and call; a
	// ToolSet the core refused leaves it nothing.
	request, _ := model.LastRequest()
	if len(request.Tools) == 0 {
		t.Fatal("the model was offered no Tool: the server's good tools are lost with its bad entries")
	}
	tools, err := set.Tools(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools {
		names = append(names, tool.Spec().Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"a", "b"}) {
		t.Fatalf("tools = %v, want a and b", names)
	}
	skipped := set.Skipped()
	if len(skipped) != 2 || skipped[0].Name != "a" || skipped[1].Name != "" || skipped[0].Reason == "" || skipped[1].Reason == "" {
		t.Fatalf("Skipped = %+v, want the duplicate a and the blank name, each with a reason", skipped)
	}
}
