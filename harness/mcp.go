package harness

import (
	"context"
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// MCPServers is where the Harness finds the MCP servers whose tools every
// Agent has, and changes them. A Run holds them from its admission to its end.
type MCPServers interface {
	// Current is the ToolSets a new Run gets, in a stable order, and a
	// version that changes whenever they do.
	Current() (sets []models.ToolSet, version uint64)
	// Pin is Current for a Run being admitted: it also keeps every server the
	// Run may use from stopping or closing until release.
	Pin() (sets []models.ToolSet, version uint64, release func())
	// List is every server by name, with how each stands, and what is wrong
	// in the file that names them.
	List() contract.MCPServerList
	// Put adds a server, or replaces the one of its name.
	Put(contract.MCPServer) (contract.MCPServerInfo, error)
	// Change changes the parts of the server of a name that c gives.
	Change(name string, c contract.ChangeMCPServer) (contract.MCPServerInfo, error)
	// Remove takes the server of a name out.
	Remove(name string) error
	// Check connects the server of a name and lists its tools now, and
	// answers how it stands.
	Check(ctx context.Context, name string) (contract.MCPServerInfo, error)
}

// errNoMCP refuses a change when the Harness has no MCP servers.
var errNoMCP = models.ErrorOf(models.CodeInvalidArgument, "harness: this Daemon keeps no MCP servers, since it has no configuration directory to keep them in")

// mcpTools are the ToolSets of the MCP servers as an Agent installs them, and
// their version, which only grows.
type mcpTools struct {
	sets    []profile.ToolSet
	version uint64
}

// pinMCP pins the MCP servers for a Run being admitted, and returns them with
// the release of the pin; with no servers it pins nothing.
func (h *Harness) pinMCP() (mcpTools, func()) {
	if h.cfg.MCP == nil {
		return mcpTools{}, func() {}
	}
	sets, version, release := h.cfg.MCP.Pin()
	return toolsOf(sets, version), release
}

// currentMCP is the MCP servers a new Run would get, pinned by nothing: for
// an Agent registered with no Run.
func (h *Harness) currentMCP() mcpTools {
	if h.cfg.MCP == nil {
		return mcpTools{}
	}
	return toolsOf(h.cfg.MCP.Current())
}

// toolsOf installs each ToolSet listed: the catalog names each tool, and the
// model loads the ones it needs, so a server of many tools does not fill
// every request.
func toolsOf(sets []models.ToolSet, version uint64) mcpTools {
	out := make([]profile.ToolSet, len(sets))
	for i, set := range sets {
		out[i] = profile.ToolSet{Set: set, Mode: profile.ToolSetListed}
	}
	return mcpTools{sets: out, version: version}
}

// listMCPServers answers GET RouteMCPServers.
func (h *Harness) listMCPServers(w http.ResponseWriter, _ *http.Request) {
	list := contract.MCPServerList{Servers: []contract.MCPServerInfo{}}
	if h.cfg.MCP != nil {
		list = h.cfg.MCP.List()
	}
	writeJSON(w, http.StatusOK, list)
}

// putMCPServer answers POST RouteMCPServers.
func (h *Harness) putMCPServer(w http.ResponseWriter, r *http.Request) {
	var body contract.MCPServer
	if !decode(w, r, &body) {
		return
	}
	h.changeMCP(w, func(m MCPServers) (contract.MCPServerInfo, error) { return m.Put(body) })
}

// changeMCPServer answers POST RouteMCPServer.
func (h *Harness) changeMCPServer(w http.ResponseWriter, r *http.Request) {
	var body contract.ChangeMCPServer
	if !decode(w, r, &body) {
		return
	}
	name := r.PathValue("id")
	h.changeMCP(w, func(m MCPServers) (contract.MCPServerInfo, error) { return m.Change(name, body) })
}

// removeMCPServer answers DELETE RouteMCPServer.
func (h *Harness) removeMCPServer(w http.ResponseWriter, r *http.Request) {
	if h.cfg.MCP == nil {
		writeError(w, errNoMCP)
		return
	}
	if err := h.cfg.MCP.Remove(r.PathValue("id")); err != nil {
		writeError(w, err)
		return
	}
	h.hub.send(contract.NoticeMCPServers)
	w.WriteHeader(http.StatusNoContent)
}

// checkMCPServer answers POST RouteCheckMCPServer.
func (h *Harness) checkMCPServer(w http.ResponseWriter, r *http.Request) {
	if h.cfg.MCP == nil {
		writeError(w, errNoMCP)
		return
	}
	info, err := h.cfg.MCP.Check(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

// changeMCP runs a change of the MCP servers, tells the Clients, and answers
// with the server it added or changed.
func (h *Harness) changeMCP(w http.ResponseWriter, change func(MCPServers) (contract.MCPServerInfo, error)) {
	if h.cfg.MCP == nil {
		writeError(w, errNoMCP)
		return
	}
	info, err := change(h.cfg.MCP)
	if err != nil {
		writeError(w, err)
		return
	}
	h.hub.send(contract.NoticeMCPServers)
	writeJSON(w, http.StatusOK, info)
}
