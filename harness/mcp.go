package harness

import (
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// ToolServer is one server as a Run lists it: its tools have the IDs that call
// takes, "<server>.<tool>".
type ToolServer struct {
	Name, Description string
	Tools             []models.Tool
}

// mcp is the ToolProvider as the MCP servers it has, or nil.
func (h *Harness) mcp() MCPServers {
	servers, _ := h.cfg.ToolProvider.(MCPServers)
	return servers
}

// tellMCP tells the Clients that the MCP servers changed, when there can be any.
func (h *Harness) tellMCP() {
	if h.mcp() != nil {
		h.hub.send(contract.NoticeMCPServers)
	}
}

// mountMCP adds the routes that manage the MCP servers.
func (h *Harness) mountMCP(mux *http.ServeMux) {
	if servers := h.mcp(); servers != nil {
		servers.Mount(mux, h.tellMCP)
	}
}

// pinMCP pins the servers of the ToolProvider for the Run of a Session being
// admitted, and returns their release. With no provider, or none of its
// servers on, the Run holds nothing.
func (h *Harness) pinMCP(id string) (release func()) {
	if h.cfg.ToolProvider == nil {
		return func() {}
	}
	held, changed := h.cfg.ToolProvider.Pin()
	if changed {
		h.tellMCP()
	}
	if held == nil {
		return func() {}
	}
	h.sessions.withRun(id, func(run *inFlight) { run.mcp = &mcpRunPin{held: held, servers: map[string]ToolServer{}} })
	return held.Release
}

// extensions are the names of the extensions that are mounted, never nil.
func (h *Harness) extensions() []string {
	if h.cfg.ToolProvider == nil {
		return []string{}
	}
	return []string{h.cfg.ToolProvider.Name()}
}
