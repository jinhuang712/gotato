package harness

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"sync"
	"sync/atomic"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// frozenMCPTool is the frozen ToolSpec of one upfront MCP tool kept for a
// Session across Runs until compaction rebases it.
type frozenMCPTool struct {
	ID          string            `json:"id"`
	Description string            `json:"description,omitempty"`
	InputSchema json.RawMessage   `json:"input_schema,omitempty"`
	Effect      models.ToolEffect `json:"effect,omitempty"`
}

func (f frozenMCPTool) spec() models.ToolSpec {
	return models.ToolSpec{
		ID:          f.ID,
		Name:        f.ID,
		Description: f.Description,
		InputSchema: slices.Clone(f.InputSchema),
		Effect:      f.Effect,
	}
}

func parseFrozenMCP(raw string) ([]frozenMCPTool, bool) {
	if raw == "" {
		return nil, false
	}
	var out []frozenMCPTool
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, false
	}
	return out, true
}

func marshalFrozenMCP(tools []frozenMCPTool) string {
	if tools == nil {
		tools = []frozenMCPTool{}
	}
	raw, err := json.Marshal(tools)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func sameFrozenMCP(a, b []frozenMCPTool) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Description != b[i].Description || a[i].Effect != b[i].Effect || !bytes.Equal(a[i].InputSchema, b[i].InputSchema) {
			return false
		}
	}
	return true
}

// mcpRunPin holds the live MCP ToolSets pinned for a Session's in-flight Run
// (and any follow-on Runs under the same admission). admitted stays false
// during pre-admission NewSession so unreachable MCP servers never delay
// POST /prompt admission.
type mcpRunPin struct {
	sets     []models.ToolSet
	version  uint64
	admitted atomic.Bool
}

func (h *Harness) setMCPPin(id string, tools mcpTools) func() {
	pin := &mcpRunPin{sets: tools.sets, version: tools.version}
	h.mu.Lock()
	h.mcpPins[id] = pin
	h.mu.Unlock()
	return func() {
		h.mu.Lock()
		if h.mcpPins[id] == pin {
			delete(h.mcpPins, id)
		}
		h.mu.Unlock()
	}
}

func (h *Harness) markMCPAdmitted(id string) {
	h.mu.Lock()
	pin := h.mcpPins[id]
	h.mu.Unlock()
	if pin != nil {
		pin.admitted.Store(true)
	}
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
	sets, _ := h.cfg.MCP.Current()
	return sets
}

// mcpVersions returns a deterministic version map of every enabled MCP server
// from the local configuration without making network connections.
func (h *Harness) mcpVersions() map[string]string {
	if h.cfg.MCP == nil {
		return nil
	}
	list := h.cfg.MCP.List()
	versions := make(map[string]string)
	for _, srv := range list.Servers {
		if srv.Disabled {
			continue
		}
		versions[srv.Name] = mcpServerVersion(srv)
	}
	if len(versions) == 0 {
		return nil
	}
	return versions
}

func mcpServerVersion(srv contract.MCPServerInfo) string {
	var disabled []string
	for _, t := range srv.Tools {
		if t.Disabled {
			disabled = append(disabled, t.Name)
		}
	}
	slices.Sort(disabled)
	raw, _ := json.Marshal(struct {
		Kind     contract.MCPKind
		Command  string
		Args     []string
		URL      string
		Env      []string
		Headers  []string
		Disabled []string
	}{srv.Kind, srv.Command, srv.Args, srv.URL, srv.EnvNames, srv.HeaderNames, disabled})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:6])
}

// sessionMCPSource supplies each Session's frozen upfront active MCP tools
// without mutating request.Tools when mcp.json hot-reloads between Runs.
type sessionMCPSource struct{ h *Harness }

var _ core.ToolSource = sessionMCPSource{}

func (s sessionMCPSource) Tools(ctx context.Context) ([]models.Tool, error) {
	id := string(host.SessionIDFromContext(ctx))
	if id == "" || s.h.cfg.MCP == nil {
		return nil, nil
	}
	frozen, isFrozen, pin := s.h.mcpFreezeState(id)
	if isFrozen {
		return s.h.wrapFrozenTools(frozen), nil
	}
	// [LIVENESS] pre-admission NewSession never dials MCP servers so an unreachable server cannot delay prompt admission.
	if pin != nil && !pin.admitted.Load() {
		return nil, nil
	}
	sets := s.h.liveMCPSets(id)
	resolved := resolveMCPTools(ctx, sets)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	s.h.freezeSessionMCP(id, resolved)
	return s.h.wrapFrozenTools(resolved), nil
}

func (h *Harness) mcpFreezeState(id string) (frozen []frozenMCPTool, isFrozen bool, pin *mcpRunPin) {
	h.mu.Lock()
	defer h.mu.Unlock()
	pin = h.mcpPins[id]
	if f := h.sessions[id]; f != nil && f.mcpFrozen {
		return slices.Clone(f.frozenMCP), true, pin
	}
	return nil, false, pin
}

func (h *Harness) freezeSessionMCP(id string, resolved []frozenMCPTool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	f := h.sessions[id]
	if f == nil {
		return
	}
	f.frozenMCP = slices.Clone(resolved)
	f.mcpFrozen = true
	if len(resolved) > 0 {
		f.frozenMCPDirty = true
	}
}

func (h *Harness) resetMCPFreeze(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if f := h.sessions[id]; f != nil {
		f.mcpFrozen = false
		f.frozenMCP = nil
		f.frozenMCPDirty = false
	}
}

// rebaseMCP mechanically updates a Session's frozen upfront MCP tools on
// compaction to match the current live pinned MCP servers. It returns true
// only when the frozen tool list actually changed.
func (h *Harness) rebaseMCP(ctx context.Context, id string) bool {
	if h.cfg.MCP == nil {
		return false
	}
	next := resolveMCPTools(ctx, h.liveMCPSets(id))
	if ctx.Err() != nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	f := h.sessions[id]
	if f == nil {
		return false
	}
	if f.mcpFrozen && sameFrozenMCP(f.frozenMCP, next) {
		return false
	}
	f.frozenMCP = slices.Clone(next)
	f.mcpFrozen = true
	f.frozenMCPDirty = true
	return true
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

func (h *Harness) wrapFrozenTools(frozen []frozenMCPTool) []models.Tool {
	if len(frozen) == 0 {
		return nil
	}
	out := make([]models.Tool, len(frozen))
	for i, f := range frozen {
		out[i] = &frozenTool{h: h, spec: f.spec()}
	}
	return out
}

type frozenTool struct {
	h    *Harness
	spec models.ToolSpec
}

func (t *frozenTool) Spec() models.ToolSpec { return t.spec }

func (t *frozenTool) Execute(ctx context.Context, use models.ToolUse, progress models.ToolProgressFunc) (models.ToolResult, error) {
	use.ToolID = t.spec.ID
	return t.h.executeMCPTool(ctx, use, progress)
}

func (h *Harness) executeMCPTool(ctx context.Context, use models.ToolUse, progress models.ToolProgressFunc) (models.ToolResult, error) {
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
	for _, candidate := range tools {
		if candidate.Spec().ID == toolName {
			args := use.Arguments
			if len(args) == 0 {
				args = json.RawMessage(`{}`)
			}
			inner := models.ToolUse{SessionID: use.SessionID, CallID: use.CallID, ToolID: toolName, Arguments: args}
			return candidate.Execute(ctx, inner, progress)
		}
	}
	return failedToolResult("MCP tool " + use.ToolID + " is not offered by server " + serverName + "."), nil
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
