package harness

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// An MCP prefix is what the requests of a Session hold of MCP servers, from the
// Turn that froze it to the next compaction, as JSON (frozenMCP). It lives in
// the Session's metadata; a Run takes it from there when it is admitted and is
// the only one to change it (mcpRunPin).
const (
	// mcpNotFrozen is no prefix yet: the next Turn lists the servers' tools.
	mcpNotFrozen = `{"pending":true}`
	// noMCPServers holds nothing: no server was on.
	noMCPServers = `{"proxies":false}`
	// mcpFixedOnly holds the two fixed tools and none of a server's.
	mcpFixedOnly = `{"proxies":true}`
)

// frozenMCP is what an MCP prefix encodes.
type frozenMCP struct {
	// Proxies says the requests hold the two fixed tools, mcp_search and
	// call_tool: they do when a server was on, also when none of its tools
	// could be listed.
	Proxies bool            `json:"proxies"`
	Tools   []frozenMCPTool `json:"tools,omitempty"`
}

// frozenMCPTool is the frozen ToolSpec of one MCP tool.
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

// encode is f as an MCP prefix.
func (f frozenMCP) encode() string {
	raw, err := json.Marshal(f)
	if err != nil {
		// [FAILURE-CLASS] a schema that is not JSON costs the Session the direct tools, and the two fixed ones still reach the servers.
		return mcpFixedOnly
	}
	return string(raw)
}

// mcpPrefix is the MCP prefix that the metadata of a Session holds.
func (in factsInput) mcpPrefix() string {
	raw := in.metadata[contract.SessionMCPTools]
	if raw == mcpNotFrozen || raw == "" && !in.hasEndedRun {
		return mcpNotFrozen
	}
	// [CONTRACT] every Run stores a prefix. A Session that ran and stored none, or a bare list of tools, is of an earlier version, whose requests always held the two fixed tools.
	out := frozenMCP{Proxies: true}
	var err error
	if strings.HasPrefix(raw, "[") {
		err = json.Unmarshal([]byte(raw), &out.Tools)
	} else {
		err = json.Unmarshal([]byte(raw), &out)
	}
	if err != nil {
		return mcpFixedOnly
	}
	return out.encode()
}

// firstPrefix is what a Run that starts with sets stores for a Session that
// has frozen nothing.
func firstPrefix(sets []models.ToolSet) string {
	if len(sets) == 0 {
		return noMCPServers
	}
	return mcpNotFrozen
}

// compactedSinceLastRun reports whether a compaction closed part of a Session
// after its last request: the next one lists the MCP servers anew.
func (h *Harness) compactedSinceLastRun(ctx context.Context, rec *record.Record) (bool, error) {
	// A stored Record lists the Runs since its last Checkpoint, which a compaction, a way back and a fork write: only a Session with Segments and no Run is worth the read of its log.
	if len(rec.Runs()) > 0 || len(rec.Segments()) == 0 {
		return false, nil
	}
	events, err := h.runner.Events(ctx, rec.ID())
	if err != nil {
		return false, err
	}
	for _, event := range slices.Backward(events) {
		switch event.(type) {
		case core.CompactionEnded:
			return true, nil
		case core.ReplyStarted, core.RunStarted, core.RunEnded:
			return false, nil
		}
	}
	return false, nil
}

// mcpPrefix is the MCP prefix of a Session: of its Run, while one goes.
func (h *Harness) mcpPrefix(id string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if pin := h.mcpPins[id]; pin != nil {
		return pin.prefix
	}
	if f := h.sessions[id]; f != nil {
		return f.mcp
	}
	return mcpNotFrozen
}

// mcpReach is how the Session's model comes to a server added now: through the
// two fixed tools, which it has or is given at its next Turn, or not before a
// compaction, when it began with no server.
func (h *Harness) mcpReach(id string) postoffice.MCPReach {
	if h.mcpPrefix(id) == noMCPServers {
		return postoffice.MCPAfterCompaction
	}
	return postoffice.MCPThroughFixedTools
}

// resetMCPFreeze has the Run about to start freeze the MCP prefix anew.
func (h *Harness) resetMCPFreeze(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if pin := h.mcpPins[id]; pin != nil {
		pin.prefix = mcpNotFrozen
	}
}

// inheritMCP gives the metadata of a Session about to be spawned the MCP
// prefix of its caller.
func (h *Harness) inheritMCP(callerID string, metadata map[string]string) {
	if prefix := h.mcpPrefix(callerID); prefix != mcpNotFrozen {
		metadata[contract.SessionMCPTools] = prefix
	}
}

// mcpPreparer freezes the MCP prefix of a Session right before the first
// request that holds it: at the first Turn, and at the one after a compaction.
// It comes after AutoCompactor and before segmentNoticePreparer, whose letters
// hide the compaction.
type mcpPreparer struct{ h *Harness }

var _ core.TurnPreparer = mcpPreparer{}

func (p mcpPreparer) PrepareTurn(ctx context.Context, pending core.PendingTurn) (core.TurnPrepared, error) {
	id := string(pending.SessionID)
	pin := p.h.mcpPin(id)
	holder, ok := pending.Transcript.(recordHolder)
	if !ok || pin == nil || p.h.cfg.MCP == nil {
		return core.TurnPrepared{}, nil
	}
	rec, held := holder.Record(), p.h.mcpPrefix(id)
	if _, compacted := closedThisTurn(rec.Events()); held != mcpNotFrozen && !compacted {
		return core.TurnPrepared{}, nil
	}
	next := resolveMCP(ctx, pin.sets).encode()
	if err := ctx.Err(); err != nil || next == held {
		return core.TurnPrepared{}, err
	}
	// [DATA-LOSS] the prefix is stored before the request that holds it, and a failed write ends the Run: a Daemon that takes over after a crash sends the tools the Record holds.
	if err := flushBeforeNotice(ctx, pending); err != nil {
		return core.TurnPrepared{}, err
	}
	rec.Set(contract.SessionMCPTools, next)
	if err := flushBeforeNotice(ctx, pending); err != nil {
		return core.TurnPrepared{}, err
	}
	p.h.mu.Lock()
	pin.prefix = next
	p.h.mu.Unlock()
	return core.TurnPrepared{Changed: true}, nil
}
