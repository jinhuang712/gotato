package client

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

func rulePath(slug string) string {
	return strings.Replace(contract.RouteRule, "{slug}", url.PathEscape(slug), 1)
}

// Rules lists atomic rules across the global layer and optional workspace.
func (c *Client) Rules(ctx context.Context, workspace string) (contract.AtomicRuleList, error) {
	path := contract.RouteRules
	if workspace != "" {
		path += "?workspace=" + url.QueryEscape(workspace)
	}
	var out contract.AtomicRuleList
	err := c.call(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// RulesEverywhere lists the global atomic rules, and those of every named
// Workspace, of the folders it binds, and of every folder a listed Session
// works in.
func (c *Client) RulesEverywhere(ctx context.Context) (contract.AtomicRuleList, error) {
	var out contract.AtomicRuleList
	err := c.call(ctx, http.MethodGet, contract.RouteRules+"?everywhere=true", nil, &out)
	return out, err
}

// Rule fetches one atomic rule by scope, optional workspace, and slug.
func (c *Client) Rule(ctx context.Context, scope, workspace, slug string) (contract.AtomicRuleInfo, error) {
	q := url.Values{}
	if scope != "" {
		q.Set("scope", scope)
	}
	if workspace != "" {
		q.Set("workspace", workspace)
	}
	path := rulePath(slug)
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out contract.AtomicRuleInfo
	err := c.call(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// SaveRule creates or updates an atomic rule.
func (c *Client) SaveRule(ctx context.Context, req contract.SaveRule) (contract.AtomicRuleInfo, error) {
	var out contract.AtomicRuleInfo
	err := c.call(ctx, http.MethodPost, contract.RouteRules, req, &out)
	return out, err
}

// SetRuleEnabled enables or disables an atomic rule.
func (c *Client) SetRuleEnabled(ctx context.Context, slug string, req contract.SetRuleEnabled) (contract.AtomicRuleInfo, error) {
	var out contract.AtomicRuleInfo
	err := c.call(ctx, http.MethodPost, rulePath(slug), req, &out)
	return out, err
}

// DeleteRule removes an atomic rule by scope, optional workspace, slug, and optional revision.
func (c *Client) DeleteRule(ctx context.Context, scope, workspace, slug string, expectedRevision *string) error {
	q := url.Values{}
	if scope != "" {
		q.Set("scope", scope)
	}
	if workspace != "" {
		q.Set("workspace", workspace)
	}
	if expectedRevision != nil {
		q.Set("revision", *expectedRevision)
	}
	path := rulePath(slug)
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	return c.call(ctx, http.MethodDelete, path, nil, nil)
}
