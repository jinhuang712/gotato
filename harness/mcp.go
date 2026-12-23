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

// DecodeJSON reads the body of a request to a route of the MCP servers into into,
// as strictly as the Daemon's own routes do: at most 1 MiB, with no unknown
// field and nothing after the value. An empty body leaves into zero. It answers
// the request itself and reports false when the body is wrong.
func DecodeJSON(w http.ResponseWriter, r *http.Request, into any) bool { return decode(w, r, into) }

// WriteJSON answers a request to a route of the MCP servers with value as JSON.
func WriteJSON(w http.ResponseWriter, status int, value any) { writeJSON(w, status, value) }

// WriteError answers a request to a route of the MCP servers with err, as the
// Daemon's own routes do: the status its code has, and no detail of a 5xx.
func WriteError(w http.ResponseWriter, err error) { writeError(w, err) }
