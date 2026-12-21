package client

import (
	"context"
	"net/http"
	"net/url"

	"github.com/jinhuang712/gotato/harness/contract"
)

// RuleProposals lists queued rule proposals, optionally filtered by status.
func (c *Client) RuleProposals(ctx context.Context, status string) (contract.RuleProposalList, error) {
	path := contract.RouteRuleProposals
	if status != "" {
		path += "?status=" + url.QueryEscape(status)
	}
	var out contract.RuleProposalList
	err := c.call(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// ApproveRuleProposal approves a pending rule proposal with optional user edits.
func (c *Client) ApproveRuleProposal(ctx context.Context, id string, overrides contract.ApproveProposal) (contract.ApprovedProposal, error) {
	var out contract.ApprovedProposal
	err := c.call(ctx, http.MethodPost, pathOf(contract.RouteRuleProposalApprove, id), overrides, &out)
	return out, err
}

// DismissRuleProposal dismisses a pending rule proposal.
func (c *Client) DismissRuleProposal(ctx context.Context, id string) (contract.RuleProposal, error) {
	var out contract.RuleProposal
	err := c.call(ctx, http.MethodPost, pathOf(contract.RouteRuleProposalDismiss, id), nil, &out)
	return out, err
}
