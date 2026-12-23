package harness

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/models"
)

// RulesService manages Gotato-specific atomic rule files across global and
// workspace layers.
type RulesService interface {
	List(workspace string) contract.AtomicRuleList
	// Everywhere lists the global rules, then those of every named Workspace
	// and of the folders it binds, then those of folders.
	Everywhere(folders []string) contract.AtomicRuleList
	Get(scope, workspace, slug string) (contract.AtomicRuleInfo, error)
	Save(req contract.SaveRule) (contract.AtomicRuleInfo, error)
	SetEnabled(slug string, req contract.SetRuleEnabled) (contract.AtomicRuleInfo, error)
	Delete(scope, workspace, slug string, expectedRevision *string) error
}

var errNoRules = models.ErrorOf(models.CodeInvalidArgument, "harness: this Daemon has no atomic rules store configured")

func (h *Harness) listRules(w http.ResponseWriter, r *http.Request) {
	if h.cfg.Rules == nil {
		writeJSON(w, http.StatusOK, contract.AtomicRuleList{Rules: []contract.AtomicRuleInfo{}})
		return
	}
	if r.URL.Query().Get("everywhere") == "true" {
		folders, err := h.sessionFolders(r.Context())
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, h.cfg.Rules.Everywhere(folders))
		return
	}
	ws, err := h.optionalWorkspaceQuery(r)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.cfg.Rules.List(ws))
}

// sessionFolders are the folders the newest Sessions work in, each once, that
// of the Session updated last first.
func (h *Harness) sessionFolders(ctx context.Context) ([]string, error) {
	infos, err := h.newest(ctx)
	if err != nil {
		return nil, err
	}
	var folders []string
	for _, info := range infos {
		if dir := h.sessions.view(info.ID, factsOfInfo(info)).workspace; dir != "" && !slices.Contains(folders, dir) {
			folders = append(folders, dir)
		}
	}
	return folders, nil
}

func (h *Harness) getRule(w http.ResponseWriter, r *http.Request) {
	scope, ws, ok := h.ruleQueryTarget(w, r)
	if !ok {
		return
	}
	info, err := h.cfg.Rules.Get(scope, ws, r.PathValue("slug"))
	if err != nil {
		writeError(w, mapRuleError(err))
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (h *Harness) saveRule(w http.ResponseWriter, r *http.Request) {
	var req contract.SaveRule
	if !h.decodeRuleBody(w, r, &req, &req.Workspace) {
		return
	}
	h.writeRuleResult(w, func() (contract.AtomicRuleInfo, error) { return h.cfg.Rules.Save(req) })
}

func (h *Harness) setRuleEnabled(w http.ResponseWriter, r *http.Request) {
	var req contract.SetRuleEnabled
	if !h.decodeRuleBody(w, r, &req, &req.Workspace) {
		return
	}
	if req.Enabled == nil {
		writeError(w, models.ErrorOf(models.CodeInvalidArgument, "harness: enabled is required"))
		return
	}
	slug := r.PathValue("slug")
	h.writeRuleResult(w, func() (contract.AtomicRuleInfo, error) { return h.cfg.Rules.SetEnabled(slug, req) })
}

func (h *Harness) deleteRule(w http.ResponseWriter, r *http.Request) {
	scope, ws, ok := h.ruleQueryTarget(w, r)
	if !ok {
		return
	}
	var rev *string
	if r.URL.Query().Has("revision") {
		v := r.URL.Query().Get("revision")
		rev = &v
	}
	if err := h.cfg.Rules.Delete(scope, ws, r.PathValue("slug"), rev); err != nil {
		writeError(w, mapRuleError(err))
		return
	}
	h.hub.send(contract.NoticeRules)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Harness) ruleQueryTarget(w http.ResponseWriter, r *http.Request) (scope, ws string, ok bool) {
	if h.cfg.Rules == nil {
		writeError(w, errNoRules)
		return "", "", false
	}
	ws, err := h.optionalWorkspaceQuery(r)
	if err != nil {
		writeError(w, err)
		return "", "", false
	}
	return strings.TrimSpace(r.URL.Query().Get("scope")), ws, true
}

func (h *Harness) decodeRuleBody(w http.ResponseWriter, r *http.Request, dst any, wsField *string) bool {
	if h.cfg.Rules == nil {
		writeError(w, errNoRules)
		return false
	}
	if !decode(w, r, dst) {
		return false
	}
	if strings.TrimSpace(*wsField) != "" {
		ws, err := h.resolveWorkspace(*wsField)
		if err != nil {
			writeError(w, err)
			return false
		}
		*wsField = ws
	} else {
		*wsField = ""
	}
	return true
}

func (h *Harness) writeRuleResult(w http.ResponseWriter, mutate func() (contract.AtomicRuleInfo, error)) {
	info, err := mutate()
	if err != nil {
		writeError(w, mapRuleError(err))
		return
	}
	h.hub.send(contract.NoticeRules)
	writeJSON(w, http.StatusOK, info)
}

func (h *Harness) optionalWorkspaceQuery(r *http.Request) (string, error) {
	raw := r.URL.Query().Get("workspace")
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	return h.resolveWorkspace(raw)
}

func mapRuleError(err error) error {
	return coded(err, rules.ErrNotFound, rules.ErrInvalid, rules.ErrConflict)
}

// coded gives err the code of the one of a store's errors that it is, so that
// a Client is answered with the status of that code.
func coded(err, notFound, invalid, conflict error) error {
	switch {
	case errors.Is(err, notFound):
		return models.ErrorOf(models.CodeNotFound, err.Error())
	case errors.Is(err, invalid):
		return models.ErrorOf(models.CodeInvalidArgument, err.Error())
	case errors.Is(err, conflict):
		return models.ErrorOf(models.CodeInvalidState, err.Error())
	}
	return err
}
