package harness

import (
	"net/http"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

// listRuleProposals answers GET RouteRuleProposals.
func (h *Harness) listRuleProposals(w http.ResponseWriter, r *http.Request) {
	if h.cfg.Proposals == nil {
		WriteJSON(w, http.StatusOK, contract.RuleProposalList{Proposals: []contract.RuleProposal{}})
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	list, err := h.cfg.Proposals.List(status)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, list)
}

// approveRuleProposal answers POST RouteRuleProposalApprove.
func (h *Harness) approveRuleProposal(w http.ResponseWriter, r *http.Request) {
	if h.cfg.Proposals == nil {
		WriteError(w, errNoProposals)
		return
	}
	var overrides contract.ApproveProposal
	if !DecodeJSON(w, r, &overrides) {
		return
	}
	approved, err := h.cfg.Proposals.Approve(r.PathValue("id"), overrides)
	if err != nil {
		WriteError(w, err)
		return
	}
	h.hub.send(contract.NoticeRuleProposals)
	h.hub.send(contract.NoticeRules)
	WriteJSON(w, http.StatusOK, approved)
}

// dismissRuleProposal answers POST RouteRuleProposalDismiss.
func (h *Harness) dismissRuleProposal(w http.ResponseWriter, r *http.Request) {
	if h.cfg.Proposals == nil {
		WriteError(w, errNoProposals)
		return
	}
	dismissed, err := h.cfg.Proposals.Dismiss(r.PathValue("id"))
	if err != nil {
		WriteError(w, err)
		return
	}
	h.hub.send(contract.NoticeRuleProposals)
	WriteJSON(w, http.StatusOK, dismissed)
}
