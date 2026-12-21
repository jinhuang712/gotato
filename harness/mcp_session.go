package harness

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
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
	Sequential  bool              `json:"sequential,omitempty"`
}

func (f frozenMCPTool) spec() models.ToolSpec {
	return models.ToolSpec{
		ID:          f.ID,
		Name:        f.ID,
		Description: f.Description,
		InputSchema: slices.Clone(f.InputSchema),
		Effect:      f.Effect,
		Sequential:  f.Sequential,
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
		if a[i].ID != b[i].ID || a[i].Description != b[i].Description || a[i].Effect != b[i].Effect || a[i].Sequential != b[i].Sequential || !bytes.Equal(a[i].InputSchema, b[i].InputSchema) {
			return false
		}
	}
	return true
}

// mcpRunPin holds the live MCP ToolSets pinned for a Session's in-flight Run
// (and any follow-on Runs under the same admission). skippedInit skips the
// single pre-admission core.NewSession ToolSource pass deterministically so
// unreachable MCP servers never delay POST /prompt admission while Turn 1
// always resolves live MCP tools.
type mcpRunPin struct {
	sets        []models.ToolSet
	version     uint64
	skippedInit atomic.Bool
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
	sets, _ := h.cfg.MCP.Current()
	return sets
}

// mcpVersionsFor returns a deterministic version map for the exact pinned MCP
// ToolSets without making network connections.
func (h *Harness) mcpVersionsFor(sets []models.ToolSet) map[string]string {
	if h.cfg.MCP == nil || len(sets) == 0 {
		return nil
	}
	pinned := make(map[string]models.ToolSet, len(sets))
	for _, set := range sets {
		pinned[set.Spec().Name] = set
	}
	return pinnedMCPVersions(pinned, h.cfg.MCP.List().Servers)
}

func pinnedMCPVersions(pinned map[string]models.ToolSet, servers []contract.MCPServerInfo) map[string]string {
	versions := make(map[string]string, len(pinned))
	for _, srv := range servers {
		if srv.Disabled {
			continue
		}
		if _, ok := pinned[srv.Name]; ok {
			versions[srv.Name] = mcpServerVersion(srv)
		}
	}
	for name, set := range pinned {
		if _, ok := versions[name]; !ok {
			versions[name] = fallbackMCPVersion(set.Spec())
		}
	}
	return versions
}

func fallbackMCPVersion(spec models.ToolSetSpec) string {
	sum := sha256.Sum256([]byte(spec.Name + "\x00" + spec.Description))
	return hex.EncodeToString(sum[:6])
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
	frozen, isFrozen := s.h.mcpFrozenTools(id)
	if isFrozen {
		return s.h.wrapFrozenTools(frozen), nil
	}
	// [LIVENESS] skip the single pre-admission core.NewSession pass deterministically so unreachable MCP servers never delay prompt admission, while Turn 1 always resolves live tools.
	if lease, ok := ctx.Value(runLeaseKey{}).(*runLease); ok && lease.pin != nil {
		if lease.pin.skippedInit.CompareAndSwap(false, true) {
			return nil, nil
		}
	}
	sets := s.h.liveMCPSets(id)
	resolved := resolveMCPTools(ctx, sets)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	frozen = s.h.freezeSessionMCP(id, resolved)
	return s.h.wrapFrozenTools(frozen), nil
}

func (h *Harness) mcpFrozenTools(id string) ([]frozenMCPTool, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if f := h.sessions[id]; f != nil && f.mcpFrozen {
		return slices.Clone(f.frozenMCP), true
	}
	return nil, false
}

func (h *Harness) freezeSessionMCP(id string, resolved []frozenMCPTool) []frozenMCPTool {
	h.mu.Lock()
	defer h.mu.Unlock()
	f := h.sessions[id]
	if f == nil {
		return resolved
	}
	// [CONCURRENCY] first writer wins so concurrent Turn 1 resolutions never overwrite the frozen tool list.
	if f.mcpFrozen {
		return slices.Clone(f.frozenMCP)
	}
	f.frozenMCP = slices.Clone(resolved)
	f.mcpFrozen = true
	if len(resolved) > 0 || f.mcpInStore {
		f.frozenMCPDirty = true
	}
	return slices.Clone(f.frozenMCP)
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
