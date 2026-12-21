package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// mcpSearchTool lists live MCP servers and returns full JSON parameter schemas
// in the tool result without mutating request.Tools.
func (h *Harness) mcpSearchTool() models.Tool {
	schema, err := models.NewFuncTool(contract.ToolMCPSearch,
		"List live MCP servers or inspect full parameter schemas of MCP tools (especially ones added or changed mid-conversation) without changing the tool list.",
		func(context.Context, contract.MCPSearchArgs) (string, error) { return "", nil })
	if err != nil {
		panic(fmt.Sprintf("harness: build %s: %v", contract.ToolMCPSearch, err))
	}
	spec := schema.Spec()
	spec.Effect = models.ToolEffectRead
	return &proxyTool{spec: spec, run: h.runMCPSearch}
}

// callToolTool invokes any live MCP tool by qualified name (server.tool).
func (h *Harness) callToolTool() models.Tool {
	schema, err := models.NewFuncTool(contract.ToolCallTool,
		"Invoke a live MCP tool by its qualified name (server.tool) with a JSON object of arguments. Use mcp_search first to inspect schemas for tools added mid-conversation.",
		func(context.Context, contract.CallToolArgs) (string, error) { return "", nil })
	if err != nil {
		panic(fmt.Sprintf("harness: build %s: %v", contract.ToolCallTool, err))
	}
	spec := schema.Spec()
	// [CONCURRENCY] call_tool can invoke any mutating MCP tool dynamically, so it runs sequentially.
	spec.Sequential = true
	return &proxyTool{spec: spec, run: h.runCallTool}
}

type proxyTool struct {
	spec models.ToolSpec
	run  func(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error)
}

func (p *proxyTool) Spec() models.ToolSpec { return p.spec }

func (p *proxyTool) Execute(ctx context.Context, use models.ToolUse, progress models.ToolProgressFunc) (models.ToolResult, error) {
	return p.run(ctx, use, progress)
}

func (h *Harness) runMCPSearch(ctx context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	var args contract.MCPSearchArgs
	if err := json.Unmarshal(use.Arguments, &args); err != nil {
		return failedToolResult("invalid mcp_search arguments: " + err.Error()), nil
	}
	sets := selectSearchSets(h.liveMCPSets(string(use.SessionID)), args)
	if len(sets) == 0 {
		return okToolResult("No matching live MCP servers are configured."), nil
	}
	resolved := resolveMCPTools(ctx, sets)
	if ctx.Err() != nil {
		return models.ToolResult{}, ctx.Err()
	}
	return okToolResult(formatMCPSearch(resolved, args)), nil
}

func selectSearchSets(sets []models.ToolSet, args contract.MCPSearchArgs) []models.ToolSet {
	if args.Server != "" {
		if target := findToolSet(sets, strings.TrimSpace(args.Server)); target != nil {
			return []models.ToolSet{target}
		}
		return nil
	}
	if len(args.Names) == 0 {
		return sets
	}
	wanted := map[string]bool{}
	for _, name := range args.Names {
		if srv, _, ok := contract.MCPToolOf(strings.TrimSpace(name)); ok {
			wanted[srv] = true
		}
	}
	var out []models.ToolSet
	for _, set := range sets {
		if wanted[set.Spec().Name] {
			out = append(out, set)
		}
	}
	return out
}

func formatMCPSearch(tools []frozenMCPTool, args contract.MCPSearchArgs) string {
	filtered := filterSearchTools(tools, args)
	if len(filtered) == 0 {
		return "No matching MCP tools found."
	}
	detailed := args.Server != "" || len(args.Names) > 0 || strings.TrimSpace(args.Query) != ""
	var b strings.Builder
	for i, t := range filtered {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "- %s: %s", t.ID, t.Description)
		if detailed && len(t.InputSchema) > 0 {
			fmt.Fprintf(&b, "\n  schema: %s", string(t.InputSchema))
		}
	}
	b.WriteString("\nCall any tool above with call_tool(tool=\"<server>.<tool>\", arguments={...}) or directly if already in your tool list.")
	return b.String()
}

func filterSearchTools(tools []frozenMCPTool, args contract.MCPSearchArgs) []frozenMCPTool {
	nameSet := map[string]bool{}
	for _, n := range args.Names {
		nameSet[strings.TrimSpace(n)] = true
	}
	query := strings.ToLower(strings.TrimSpace(args.Query))
	var out []frozenMCPTool
	for _, t := range tools {
		if len(nameSet) > 0 && !nameSet[t.ID] {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(t.ID+" "+t.Description), query) {
			continue
		}
		out = append(out, t)
	}
	return out
}

func (h *Harness) runCallTool(ctx context.Context, use models.ToolUse, progress models.ToolProgressFunc) (models.ToolResult, error) {
	var args contract.CallToolArgs
	if err := json.Unmarshal(use.Arguments, &args); err != nil {
		return failedToolResult("invalid call_tool arguments: " + err.Error()), nil
	}
	rawArgs := json.RawMessage(`{}`)
	if args.Arguments != nil {
		encoded, err := json.Marshal(args.Arguments)
		if err != nil {
			return failedToolResult("encode arguments: " + err.Error()), nil
		}
		rawArgs = encoded
	}
	return h.executeMCPTool(ctx, models.ToolUse{
		SessionID: use.SessionID, CallID: use.CallID, ToolID: strings.TrimSpace(args.Tool), Arguments: rawArgs,
	}, nil, progress)
}

func okToolResult(text string) models.ToolResult {
	return models.ToolResult{
		Status:  models.ToolResultStatusOK,
		Content: []models.ContentPart{{Kind: models.ContentKindText, Text: text}},
	}
}
