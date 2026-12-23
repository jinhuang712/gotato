package harness

import (
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
)

// listWorkspaces answers GET RouteWorkspaces.
func (h *Harness) listWorkspaces(w http.ResponseWriter, _ *http.Request) {
	list := contract.WorkspaceList{Workspaces: []contract.WorkspaceInfo{}}
	if h.cfg.Workspaces != nil {
		list = h.cfg.Workspaces.List()
	}
	WriteJSON(w, http.StatusOK, list)
}

// createWorkspace answers POST RouteWorkspaces.
func (h *Harness) createWorkspace(w http.ResponseWriter, r *http.Request) {
	var body contract.NewWorkspace
	if !DecodeJSON(w, r, &body) {
		return
	}
	h.changeWorkspaces(w, http.StatusCreated, func(ws Workspaces) (contract.WorkspaceInfo, error) { return ws.Create(body) })
}

// changeWorkspace answers POST RouteWorkspace.
func (h *Harness) changeWorkspace(w http.ResponseWriter, r *http.Request) {
	var body contract.ChangeWorkspace
	if !DecodeJSON(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	h.changeWorkspaces(w, http.StatusOK, func(ws Workspaces) (contract.WorkspaceInfo, error) { return ws.Change(id, body) })
}

// removeWorkspace answers DELETE RouteWorkspace.
func (h *Harness) removeWorkspace(w http.ResponseWriter, r *http.Request) {
	if h.cfg.Workspaces == nil {
		WriteError(w, errNoWorkspaces)
		return
	}
	if err := h.cfg.Workspaces.Remove(r.PathValue("id")); err != nil {
		WriteError(w, err)
		return
	}
	h.hub.send(contract.NoticeWorkspaces)
	w.WriteHeader(http.StatusNoContent)
}

// changeWorkspaces runs a change of the Workspaces, tells the Clients, and
// answers with the Workspace it made or changed.
func (h *Harness) changeWorkspaces(w http.ResponseWriter, status int, change func(Workspaces) (contract.WorkspaceInfo, error)) {
	if h.cfg.Workspaces == nil {
		WriteError(w, errNoWorkspaces)
		return
	}
	info, err := change(h.cfg.Workspaces)
	if err != nil {
		WriteError(w, err)
		return
	}
	h.hub.send(contract.NoticeWorkspaces)
	WriteJSON(w, status, info)
}
