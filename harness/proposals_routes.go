package harness

import (
	"net/http"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

// listRuleProposals answers GET RouteRuleProposals.
func (h *Harness) listRuleProposals(w http.ResponseWriter, r *http.Request) {
	if h.cfg.Proposals == nil {
		writeJSON(w, http.StatusOK, contract.RuleProposalList{Proposals: []contract.RuleProposal{}})
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	list, err := h.cfg.Proposals.List(status)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// approveRuleProposal answers POST RouteRuleProposalApprove.
func (h *Harness) approveRuleProposal(w http.ResponseWriter, r *http.Request) {
	if h.cfg.Proposals == nil {
		writeError(w, errNoProposals)
		return
	}
	var overrides contract.ApproveProposal
	if !decode(w, r, &overrides) {
		return
	}
	approved, err := h.cfg.Proposals.Approve(r.PathValue("id"), overrides)
	if err != nil {
		writeError(w, err)
		return
	}
	h.hub.send(contract.NoticeRuleProposals)
	h.hub.send(contract.NoticeRules)
	writeJSON(w, http.StatusOK, approved)
}

// dismissRuleProposal answers POST RouteRuleProposalDismiss.
func (h *Harness) dismissRuleProposal(w http.ResponseWriter, r *http.Request) {
	if h.cfg.Proposals == nil {
		writeError(w, errNoProposals)
		return
	}
	dismissed, err := h.cfg.Proposals.Dismiss(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	h.hub.send(contract.NoticeRuleProposals)
	writeJSON(w, http.StatusOK, dismissed)
}
