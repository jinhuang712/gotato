package harness

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// listRules answers GET RouteRules.
func (h *Harness) listRules(w http.ResponseWriter, r *http.Request) {
	if h.cfg.Rules == nil {
		WriteJSON(w, http.StatusOK, contract.AtomicRuleList{Rules: []contract.AtomicRuleInfo{}})
		return
	}
	if queryFlag(r, "everywhere") {
		folders, err := h.sessionFolders(r.Context())
		if err != nil {
			WriteError(w, err)
			return
		}
		WriteJSON(w, http.StatusOK, h.cfg.Rules.Everywhere(folders))
		return
	}
	workspace, err := h.optionalWorkspace(r.URL.Query().Get("workspace"))
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, h.cfg.Rules.List(workspace))
}

// sessionFolders are the folders the newest Sessions work in, each once, that
// of the Session updated last first.
func (h *Harness) sessionFolders(ctx context.Context) ([]string, error) {
	asOf := h.sessions.changesSoFar()
	infos, err := h.newest(ctx)
	if err != nil {
		return nil, err
	}
	var folders []string
	for _, info := range infos {
		if dir := h.sessions.view(info.ID, h.factsOfInfo(info), asOf).workspace; dir != "" && !slices.Contains(folders, dir) {
			folders = append(folders, dir)
		}
	}
	return folders, nil
}

// getRule answers GET RouteRule.
func (h *Harness) getRule(w http.ResponseWriter, r *http.Request) {
	at, ok := h.ruleOf(w, r)
	if !ok {
		return
	}
	info, err := h.cfg.Rules.Get(at.scope, at.workspace, at.slug)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, info)
}

// saveRule answers POST RouteRules.
func (h *Harness) saveRule(w http.ResponseWriter, r *http.Request) {
	var request contract.SaveRule
	if !h.decodeRule(w, r, &request) {
		return
	}
	workspace, err := h.optionalWorkspace(request.Workspace)
	if err != nil {
		WriteError(w, err)
		return
	}
	request.Workspace = workspace
	info, err := h.cfg.Rules.Save(request)
	h.answerRule(w, info, err)
}

// setRuleEnabled answers POST RouteRule.
func (h *Harness) setRuleEnabled(w http.ResponseWriter, r *http.Request) {
	var request contract.SetRuleEnabled
	if !h.decodeRule(w, r, &request) {
		return
	}
	workspace, err := h.optionalWorkspace(request.Workspace)
	if err != nil {
		WriteError(w, err)
		return
	}
	request.Workspace = workspace
	if request.Enabled == nil {
		WriteError(w, models.ErrorOf(models.CodeInvalidArgument, "harness: enabled is required"))
		return
	}
	info, err := h.cfg.Rules.SetEnabled(r.PathValue("slug"), request)
	h.answerRule(w, info, err)
}

// deleteRule answers DELETE RouteRule.
func (h *Harness) deleteRule(w http.ResponseWriter, r *http.Request) {
	at, ok := h.ruleOf(w, r)
	if !ok {
		return
	}
	var expected *string
	if query := r.URL.Query(); query.Has("revision") {
		revision := query.Get("revision")
		expected = &revision
	}
	if err := h.cfg.Rules.Delete(at.scope, at.workspace, at.slug, expected); err != nil {
		WriteError(w, err)
		return
	}
	h.hub.send(contract.NoticeRules)
	w.WriteHeader(http.StatusNoContent)
}

// rulePlace says which rule a request means.
type rulePlace struct{ scope, workspace, slug string }

// ruleOf reads which rule a request without a body means, or answers it and
// reports false.
func (h *Harness) ruleOf(w http.ResponseWriter, r *http.Request) (at rulePlace, ok bool) {
	if h.cfg.Rules == nil {
		WriteError(w, errNoRules)
		return rulePlace{}, false
	}
	query := r.URL.Query()
	workspace, err := h.optionalWorkspace(query.Get("workspace"))
	if err != nil {
		WriteError(w, err)
		return rulePlace{}, false
	}
	return rulePlace{scope: strings.TrimSpace(query.Get("scope")), workspace: workspace, slug: r.PathValue("slug")}, true
}

// decodeRule reads the body of a change of a rule, or answers the request and
// reports false.
func (h *Harness) decodeRule(w http.ResponseWriter, r *http.Request, into any) bool {
	if h.cfg.Rules == nil {
		WriteError(w, errNoRules)
		return false
	}
	return DecodeJSON(w, r, into)
}

// answerRule answers a change of a rule with the rule as it is now, and tells the
// Clients.
func (h *Harness) answerRule(w http.ResponseWriter, info contract.AtomicRuleInfo, err error) {
	if err != nil {
		WriteError(w, err)
		return
	}
	h.hub.send(contract.NoticeRules)
	WriteJSON(w, http.StatusOK, info)
}

// optionalWorkspace is the workspace a request names, resolved, or "" when it
// names none.
func (h *Harness) optionalWorkspace(named string) (string, error) {
	if strings.TrimSpace(named) == "" {
		return "", nil
	}
	return h.resolveWorkspace(named)
}
