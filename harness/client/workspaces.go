package client

import (
	"context"
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Workspaces lists the named Workspaces by name, with what could not be read
// of them.
func (c *Client) Workspaces(ctx context.Context) (contract.WorkspaceList, error) {
	var out contract.WorkspaceList
	err := c.call(ctx, http.MethodGet, contract.RouteWorkspaces, nil, &out)
	return out, err
}

// NewWorkspace makes a named Workspace.
func (c *Client) NewWorkspace(ctx context.Context, w contract.NewWorkspace) (contract.WorkspaceInfo, error) {
	var out contract.WorkspaceInfo
	err := c.call(ctx, http.MethodPost, contract.RouteWorkspaces, w, &out)
	return out, err
}

// ChangeWorkspace changes the name, the folders or the rules of a Workspace,
// each only when the change gives it.
func (c *Client) ChangeWorkspace(ctx context.Context, id string, change contract.ChangeWorkspace) (contract.WorkspaceInfo, error) {
	var out contract.WorkspaceInfo
	err := c.call(ctx, http.MethodPost, pathOf(contract.RouteWorkspace, id), change, &out)
	return out, err
}

// RemoveWorkspace ends a Workspace. Its directory stays as a plain folder,
// and its Sessions go on.
func (c *Client) RemoveWorkspace(ctx context.Context, id string) error {
	return c.call(ctx, http.MethodDelete, pathOf(contract.RouteWorkspace, id), nil, nil)
}
