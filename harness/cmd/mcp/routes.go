package mcp

import (
	"net/http"

	"github.com/jinhuang712/gotato/harness"
	"github.com/jinhuang712/gotato/harness/cmd/mcp/mcppool"
	"github.com/jinhuang712/gotato/harness/contract"
)

// routes serves the management of the servers of a Pool.
type routes struct {
	pool *mcppool.Pool
	// changed tells the Clients of a change that a route made or found.
	changed func()
}

// Mount adds the routes of the MCP servers that the contract package lists. A
// route calls changed once it changed them, and the Pool does once a server
// connected, failed or stopped while idle.
func (p *Provider) Mount(mux *http.ServeMux, changed func()) {
	p.pool.OnChange(changed)
	r := routes{pool: p.pool, changed: changed}
	mux.HandleFunc("GET "+contract.RouteMCPServers, r.list)
	mux.HandleFunc("POST "+contract.RouteMCPServers, r.put)
	mux.HandleFunc("POST "+contract.RouteMCPServer, r.change)
	mux.HandleFunc("DELETE "+contract.RouteMCPServer, r.remove)
	mux.HandleFunc("POST "+contract.RouteCheckMCPServer, r.check)
}

// list answers GET RouteMCPServers.
//
// [LIVENESS] it tells no Client of an edit it finds, since a Client answers that notice by asking for the list again; the next admission, check or change of a server does.
func (r routes) list(w http.ResponseWriter, _ *http.Request) {
	harness.WriteJSON(w, http.StatusOK, r.pool.List())
}

// put answers POST RouteMCPServers.
func (r routes) put(w http.ResponseWriter, req *http.Request) {
	var body contract.MCPServer
	if !harness.DecodeJSON(w, req, &body) {
		return
	}
	info, err := r.pool.Put(body)
	r.answer(w, info, err)
}

// change answers POST RouteMCPServer.
func (r routes) change(w http.ResponseWriter, req *http.Request) {
	var body contract.ChangeMCPServer
	if !harness.DecodeJSON(w, req, &body) {
		return
	}
	info, err := r.pool.Change(req.PathValue("id"), body)
	r.answer(w, info, err)
}

// remove answers DELETE RouteMCPServer.
func (r routes) remove(w http.ResponseWriter, req *http.Request) {
	if err := r.pool.Remove(req.PathValue("id")); err != nil {
		harness.WriteError(w, err)
		return
	}
	r.tell()
	w.WriteHeader(http.StatusNoContent)
}

// check answers POST RouteCheckMCPServer. The Pool tells the Clients when the
// server stands otherwise now, which covers an edit the check found; an edit
// that changed nothing of that server is told here.
func (r routes) check(w http.ResponseWriter, req *http.Request) {
	info, err := r.pool.Check(req.Context(), req.PathValue("id"))
	if r.pool.TakeChanged() {
		r.changed()
	}
	if err != nil {
		harness.WriteError(w, err)
		return
	}
	harness.WriteJSON(w, http.StatusOK, info)
}

// answer tells the Clients of a change and answers with the server it added or
// changed, or with why it could not.
func (r routes) answer(w http.ResponseWriter, info contract.MCPServerInfo, err error) {
	if err != nil {
		harness.WriteError(w, err)
		return
	}
	r.tell()
	harness.WriteJSON(w, http.StatusOK, info)
}

// tell tells the Clients of the servers as they are now, so the next admission
// does not tell them of the same change again.
func (r routes) tell() {
	r.pool.TakeChanged()
	r.changed()
}
