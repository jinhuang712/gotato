package client

import (
	"context"
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Rules lists atomic rules across the global layer and optional workspace.
func (c *Client) Rules(ctx context.Context, workspace string) (contract.AtomicRuleList, error) {
	return c.ask[contract.AtomicRuleList](ctx, http.MethodGet, withQuery(contract.RouteRules, given("workspace", workspace)), nil)
}

// RulesEverywhere lists the global atomic rules, and those of every named
// Workspace, of the folders it binds, and of every folder a listed Session
// works in.
func (c *Client) RulesEverywhere(ctx context.Context) (contract.AtomicRuleList, error) {
	return c.ask[contract.AtomicRuleList](ctx, http.MethodGet, withQuery(contract.RouteRules, given("everywhere", "true")), nil)
}

// Rule fetches one atomic rule by scope, optional workspace, and slug.
func (c *Client) Rule(ctx context.Context, scope, workspace, slug string) (contract.AtomicRuleInfo, error) {
	query := given("scope", scope, "workspace", workspace)
	return c.ask[contract.AtomicRuleInfo](ctx, http.MethodGet, withQuery(pathOf(contract.RouteRule, slug), query), nil)
}

// SaveRule creates or updates an atomic rule.
func (c *Client) SaveRule(ctx context.Context, req contract.SaveRule) (contract.AtomicRuleInfo, error) {
	return c.ask[contract.AtomicRuleInfo](ctx, http.MethodPost, contract.RouteRules, req)
}

// SetRuleEnabled enables or disables an atomic rule.
func (c *Client) SetRuleEnabled(ctx context.Context, slug string, req contract.SetRuleEnabled) (contract.AtomicRuleInfo, error) {
	return c.ask[contract.AtomicRuleInfo](ctx, http.MethodPost, pathOf(contract.RouteRule, slug), req)
}

// DeleteRule removes an atomic rule by scope, optional workspace, slug, and optional revision.
func (c *Client) DeleteRule(ctx context.Context, scope, workspace, slug string, expectedRevision *string) error {
	query := given("scope", scope, "workspace", workspace)
	if expectedRevision != nil {
		query.Set("revision", *expectedRevision)
	}
	return c.call(ctx, http.MethodDelete, withQuery(pathOf(contract.RouteRule, slug), query), nil)
}

// RuleProposals lists queued rule proposals, optionally filtered by status.
func (c *Client) RuleProposals(ctx context.Context, status string) (contract.RuleProposalList, error) {
	return c.ask[contract.RuleProposalList](ctx, http.MethodGet, withQuery(contract.RouteRuleProposals, given("status", status)), nil)
}

// ApproveRuleProposal approves a pending rule proposal with optional user edits.
func (c *Client) ApproveRuleProposal(ctx context.Context, id string, overrides contract.ApproveProposal) (contract.ApprovedProposal, error) {
	return c.ask[contract.ApprovedProposal](ctx, http.MethodPost, pathOf(contract.RouteRuleProposalApprove, id), overrides)
}

// DismissRuleProposal dismisses a pending rule proposal.
func (c *Client) DismissRuleProposal(ctx context.Context, id string) (contract.RuleProposal, error) {
	return c.ask[contract.RuleProposal](ctx, http.MethodPost, pathOf(contract.RouteRuleProposalDismiss, id), nil)
}
