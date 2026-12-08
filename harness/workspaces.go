package harness

import (
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// Workspaces is where the Harness finds the named Workspaces of the person
// and changes them. A Session in one works in its directory, which the
// registry and the sandbox read; this is the person's side of it.
type Workspaces interface {
	// List is every Workspace by name, with what could not be read of it.
	List() contract.WorkspaceList
	// Create makes a Workspace.
	Create(contract.NewWorkspace) (contract.WorkspaceInfo, error)
	// Change changes the parts of the Workspace of an ID that c gives.
	Change(id string, c contract.ChangeWorkspace) (contract.WorkspaceInfo, error)
	// Remove ends the Workspace of an ID, and leaves its directory as a plain
	// folder.
	Remove(id string) error
}

// errNoWorkspaces refuses a change when the Harness has no Workspaces.
var errNoWorkspaces = models.ErrorOf(models.CodeInvalidArgument, "harness: this Daemon keeps no named Workspaces, since it has no configuration directory to keep them in")

// listWorkspaces answers GET RouteWorkspaces.
func (h *Harness) listWorkspaces(w http.ResponseWriter, _ *http.Request) {
	list := contract.WorkspaceList{Workspaces: []contract.WorkspaceInfo{}}
	if h.cfg.Workspaces != nil {
		list = h.cfg.Workspaces.List()
	}
	writeJSON(w, http.StatusOK, list)
}

// createWorkspace answers POST RouteWorkspaces.
func (h *Harness) createWorkspace(w http.ResponseWriter, r *http.Request) {
	var body contract.NewWorkspace
	if !decode(w, r, &body) {
		return
	}
	h.changeWorkspaces(w, http.StatusCreated, func(ws Workspaces) (contract.WorkspaceInfo, error) { return ws.Create(body) })
}

// changeWorkspace answers POST RouteWorkspace.
func (h *Harness) changeWorkspace(w http.ResponseWriter, r *http.Request) {
	var body contract.ChangeWorkspace
	if !decode(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	h.changeWorkspaces(w, http.StatusOK, func(ws Workspaces) (contract.WorkspaceInfo, error) { return ws.Change(id, body) })
}

// removeWorkspace answers DELETE RouteWorkspace.
func (h *Harness) removeWorkspace(w http.ResponseWriter, r *http.Request) {
	if h.cfg.Workspaces == nil {
		writeError(w, errNoWorkspaces)
		return
	}
	if err := h.cfg.Workspaces.Remove(r.PathValue("id")); err != nil {
		writeError(w, err)
		return
	}
	h.hub.send(contract.NoticeWorkspaces)
	w.WriteHeader(http.StatusNoContent)
}

// changeWorkspaces runs a change of the Workspaces, tells the Clients, and
// answers with the Workspace it made or changed.
func (h *Harness) changeWorkspaces(w http.ResponseWriter, status int, change func(Workspaces) (contract.WorkspaceInfo, error)) {
	if h.cfg.Workspaces == nil {
		writeError(w, errNoWorkspaces)
		return
	}
	info, err := change(h.cfg.Workspaces)
	if err != nil {
		writeError(w, err)
		return
	}
	h.hub.send(contract.NoticeWorkspaces)
	writeJSON(w, status, info)
}
