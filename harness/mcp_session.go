package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"sync"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// mcpRunPin holds the live MCP ToolSets pinned for a Session's in-flight Run
// (and any follow-on Runs under the same admission), and the MCP prefix of its
// requests, which mu of the Harness guards.
type mcpRunPin struct {
	sets   []models.ToolSet
	prefix string
}

func (h *Harness) setMCPPin(id string, tools mcpTools, prefix string) func() {
	pin := &mcpRunPin{sets: tools.sets, prefix: prefix}
	h.mu.Lock()
	h.mcpPins[id] = pin
	h.mu.Unlock()
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.mcpPins[id] != pin {
			return
		}
		delete(h.mcpPins, id)
		if f := h.sessions[id]; f != nil {
			f.mcp = pin.prefix
		}
	}
}

func (h *Harness) mcpPin(id string) *mcpRunPin {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.mcpPins[id]
}

func (h *Harness) liveMCPSets(id string) []models.ToolSet {
	h.mu.Lock()
	pin := h.mcpPins[id]
	h.mu.Unlock()
	if pin != nil {
		return pin.sets
	}
	if h.cfg.MCP == nil {
		return nil
	}
	return h.cfg.MCP.Current()
}

// sessionMCPSource supplies each Session's tools of MCP servers: the two fixed
// ones and the servers' own as they were when the Session froze them, or none
// when no server was on.
type sessionMCPSource struct{ h *Harness }

var _ core.ToolSource = sessionMCPSource{}

func (s sessionMCPSource) Tools(ctx context.Context) ([]models.Tool, error) {
	id := string(host.SessionIDFromContext(ctx))
	if id == "" || s.h.cfg.MCP == nil {
		return nil, nil
	}
	prefix := s.h.mcpPrefix(id)
	if prefix != mcpNotFrozen {
		return s.h.mcpTools(prefix), nil
	}
	if s.h.mcpPin(id) != nil {
		// The Run lists them in mcpPreparer, right before its first request.
		return nil, nil
	}
	// [CONTRACT] a look at a Session before its first message shows the servers of now and freezes nothing.
	return s.h.mcpTools(resolveMCP(ctx, s.h.liveMCPSets(id)).encode()), ctx.Err()
}

// mcpTools are the tools of an MCP prefix. They are read from its encoded form
// at every Turn, so the first sends the same bytes as one after a restart.
func (h *Harness) mcpTools(prefix string) []models.Tool {
	var frozen frozenMCP
	if json.Unmarshal([]byte(prefix), &frozen) != nil {
		return nil
	}
	if !frozen.Proxies {
		return nil
	}
	out := []models.Tool{h.mcpSearchTool(), h.callToolTool()}
	for _, f := range frozen.Tools {
		out = append(out, &frozenTool{h: h, spec: f.spec()})
	}
	return out
}

// resolveMCP is what a Session freezes of the servers of sets now.
func resolveMCP(ctx context.Context, sets []models.ToolSet) frozenMCP {
	return frozenMCP{Proxies: len(sets) > 0, Tools: resolveMCPTools(ctx, sets)}
}

// resolveMCPTools resolves every ToolSet in sets concurrently into sorted
// qualified frozenMCPTool specs. A failing ToolSet is skipped so no broken
// server fails a Run.
func resolveMCPTools(ctx context.Context, sets []models.ToolSet) []frozenMCPTool {
	if len(sets) == 0 {
		return nil
	}
	perSet := make([][]frozenMCPTool, len(sets))
	var wg sync.WaitGroup
	for i, set := range sets {
		wg.Go(func() {
			tools, err := set.Tools(ctx)
			if err != nil {
				return
			}
			prefix := set.Spec().Name + "."
			entries := make([]frozenMCPTool, 0, len(tools))
			for _, t := range tools {
				spec := t.Spec()
				entries = append(entries, frozenMCPTool{
					ID:          prefix + spec.ID,
					Description: spec.Description,
					InputSchema: slices.Clone(spec.InputSchema),
					Effect:      spec.Effect,
					Sequential:  spec.Sequential,
				})
			}
			perSet[i] = entries
		})
	}
	wg.Wait()
	var out []frozenMCPTool
	for _, entries := range perSet {
		out = append(out, entries...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

type frozenTool struct {
	h    *Harness
	spec models.ToolSpec
}

func (t *frozenTool) Spec() models.ToolSpec { return t.spec }

func (t *frozenTool) Execute(ctx context.Context, use models.ToolUse, progress models.ToolProgressFunc) (models.ToolResult, error) {
	use.ToolID = t.spec.ID
	spec := t.spec
	return t.h.executeMCPTool(ctx, use, &spec, progress)
}

func (h *Harness) executeMCPTool(ctx context.Context, use models.ToolUse, frozen *models.ToolSpec, progress models.ToolProgressFunc) (models.ToolResult, error) {
	serverName, toolName, ok := contract.MCPToolOf(use.ToolID)
	if !ok {
		return failedToolResult("MCP tool name must have server.tool form: " + use.ToolID), nil
	}
	target := findToolSet(h.liveMCPSets(string(use.SessionID)), serverName)
	if target == nil {
		return failedToolResult("MCP server " + serverName + " is not available (it may have been removed or disabled)."), nil
	}
	tools, err := target.Tools(ctx)
	if err != nil {
		return failedToolResult(fmt.Sprintf("MCP server %s failed: %v", serverName, err)), nil
	}
	candidate := findMCPTool(tools, toolName)
	if candidate == nil {
		return failedToolResult("MCP tool " + use.ToolID + " is not offered by server " + serverName + "."), nil
	}
	// [SECURITY] refuse executing a frozen tool whose live effect or input schema drifted, without re-freezing mid-Run.
	if frozen != nil {
		if reason := frozenDriftReason(*frozen, candidate.Spec()); reason != "" {
			return failedToolResult(reason), nil
		}
	}
	args := use.Arguments
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	inner := models.ToolUse{SessionID: use.SessionID, CallID: use.CallID, ToolID: toolName, Arguments: args}
	return candidate.Execute(ctx, inner, progress)
}

func findMCPTool(tools []models.Tool, name string) models.Tool {
	for _, candidate := range tools {
		if candidate.Spec().ID == name {
			return candidate
		}
	}
	return nil
}

// frozenDriftReason reports why live can no longer safely execute under frozen,
// or empty when effective effect and input schema still match.
func frozenDriftReason(frozen, live models.ToolSpec) string {
	wantEffect := effectiveToolEffect(frozen.Effect)
	gotEffect := effectiveToolEffect(live.Effect)
	if wantEffect != gotEffect {
		return fmt.Sprintf("MCP tool %s changed its effect from %s to %s since this Session started; use mcp_search and call_tool, or compact the Session to refresh frozen tools.", frozen.ID, wantEffect, gotEffect)
	}
	if !equalJSONSchema(frozen.InputSchema, live.InputSchema) {
		return fmt.Sprintf("MCP tool %s changed its input schema since this Session started; use mcp_search to inspect the updated schema and call_tool to invoke it, or compact the Session to refresh frozen tools.", frozen.ID)
	}
	return ""
}

// effectiveToolEffect normalizes unspecified or unknown effects to destructive,
// matching models.ToolEffect's fail-closed ranking.
func effectiveToolEffect(e models.ToolEffect) models.ToolEffect {
	switch e {
	case models.ToolEffectRead, models.ToolEffectWriteLocal, models.ToolEffectWriteExternal:
		return e
	default:
		return models.ToolEffectDestructive
	}
}

// equalJSONSchema compares two JSON schemas semantically so key-order or
// whitespace differences across reconnects or restarts do not trigger drift.
func equalJSONSchema(a, b []byte) bool {
	a, b = bytes.TrimSpace(a), bytes.TrimSpace(b)
	if bytes.Equal(a, b) {
		return true
	}
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	var va, vb any
	if err := json.Unmarshal(a, &va); err != nil {
		return false
	}
	if err := json.Unmarshal(b, &vb); err != nil {
		return false
	}
	return reflect.DeepEqual(va, vb)
}

func findToolSet(sets []models.ToolSet, name string) models.ToolSet {
	for _, set := range sets {
		if set.Spec().Name == name {
			return set
		}
	}
	return nil
}

func failedToolResult(msg string) models.ToolResult {
	return models.ToolResult{Status: models.ToolResultStatusFailed, SafeError: msg}
}
