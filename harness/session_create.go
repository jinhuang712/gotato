package harness

import (
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// createSession answers POST RouteSessions.
func (h *Harness) createSession(w http.ResponseWriter, r *http.Request) {
	var request contract.NewSession
	if !DecodeJSON(w, r, &request) {
		return
	}
	workspace, err := h.resolveWorkspace(request.Workspace)
	if err != nil {
		WriteError(w, err)
		return
	}
	metadata, err := createMetadata(request, workspace)
	if err != nil {
		WriteError(w, err)
		return
	}
	agent, err := h.initialAgent(request.Model, request.Effort)
	if err != nil {
		WriteError(w, err)
		return
	}
	if request.ID != "" {
		defer h.sessionLife.Lock(request.ID)()
	}
	info, err := h.runner.CreateSession(r.Context(), host.CreateSessionRequest{
		ID:       request.ID,
		Agent:    agent,
		Metadata: metadata,
	})
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusCreated, h.infoOf(info, h.sessionMade(info)))
}

// initialAgent is the Agent of a new Session: that of the model and the effort
// asked for, or of the default.
func (h *Harness) initialAgent(model, effort string) (string, error) {
	setup := h.setup()
	if model == "" && effort == "" {
		// [CONTRACT] with no model at all a Session can still be made: its first prompt says what is missing.
		return h.ensureProfile(setup.DefaultModel, setup.DefaultEffort)
	}
	model, effort, err := h.choose(setup, facts{}, contract.Prompt{Model: model, Effort: effort})
	// [CONTRACT] an explicit model or effort must be offered before the Session is created.
	if err != nil {
		return "", err
	}
	return h.ensureProfile(model, effort)
}

func createMetadata(request contract.NewSession, workspace string) (map[string]string, error) {
	metadata := map[string]string{}
	for k, v := range request.Metadata {
		if isHarnessKey(k) {
			return nil, models.ErrorOf(models.CodeInvalidArgument, "harness: metadata key "+k+" is reserved")
		}
		metadata[k] = v
	}
	if workspace != "" {
		metadata[contract.SessionWorkspace] = workspace
	}
	if request.Parent != "" {
		metadata[contract.SessionParent] = request.Parent
	}
	if request.NoSubagents {
		metadata[contract.SessionNoSubagents] = "true"
	}
	return metadata, nil
}

// resolveWorkspace resolves a requested workspace through Config.ResolveWorkspace,
// or keeps it unchanged when no resolver is configured.
func (h *Harness) resolveWorkspace(asked string) (string, error) {
	if h.cfg.ResolveWorkspace == nil {
		return asked, nil
	}
	return h.cfg.ResolveWorkspace(asked)
}

// nameWorkspace names a stored workspace through Config.NameWorkspace, or keeps
// it unchanged when none is configured.
func (h *Harness) nameWorkspace(stored string) string {
	if h.cfg.NameWorkspace == nil || stored == "" {
		return stored
	}
	return h.cfg.NameWorkspace(stored)
}
