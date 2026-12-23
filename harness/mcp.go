package harness

import (
	"context"
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// ToolProvider is an extension that gives every Agent the tools of external
// servers, such as MCP servers. The Harness knows none of its protocol: it
// pins the servers for a Run and tells the model of their tools. It is safe for
// concurrent use.
type ToolProvider interface {
	// Name is what contract.Status.Extensions calls the extension.
	Name() string
	// Pin reads the configuration once and keeps the servers that are on from
	// stopping or closing until the pin is released. It starts none. A nil
	// ToolPin means that none is on, and then there is nothing to release.
	// changed reports that the configuration is another than the Clients were
	// last told of.
	Pin() (pin ToolPin, changed bool)
	// Close closes every server. Whoever gave the provider to a Harness calls
	// it once that Harness is closed.
	Close() error
}

// ToolPin holds servers for a Run and for any follow-on Run under the same
// admission.
type ToolPin interface {
	// Names are the servers it holds, in a stable order.
	Names() []string
	// List starts a server when it is stopped and lists its tools. A server
	// that fails has none. Calls for different servers may run at once.
	List(ctx context.Context, name string) ToolServer
	// Release lets the servers go. The Harness calls it once.
	Release()
}

// ToolServer is one server as a Run lists it: its tools have the IDs that call
// takes, "<server>.<tool>".
type ToolServer struct {
	Name, Description string
	Tools             []models.Tool
}

// MCPServers is what the routes ask of a ToolProvider whose servers are MCP
// servers, beside the port. A provider without it has its tools and nothing of
// MCP: no route, no server a Session can switch, and no NoticeMCPServers.
type MCPServers interface {
	// Servers is every server by name, with how each stands. It starts none
	// and tells no Client.
	Servers() []contract.MCPServerInfo
	// Processes is what the process of each running server uses, by name.
	Processes(ctx context.Context) map[string]contract.MCPProcess
	// Mount adds the routes that manage the servers. changed tells the
	// Clients: a route calls it once it changed the servers or found them
	// changed, and the provider once a server connected, failed, listed other
	// tools or stopped while idle.
	Mount(mux *http.ServeMux, changed func())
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
