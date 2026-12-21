package client

import (
	"context"
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
)

// SetSessionWorkspace assigns, switches, or detaches a Session's bound folder
// or named Workspace between Runs.
func (c *Client) SetSessionWorkspace(ctx context.Context, id string, req contract.SetSessionWorkspace) (contract.SessionInfo, error) {
	var info contract.SessionInfo
	err := c.call(ctx, http.MethodPost, pathOf(contract.RouteSessionWorkspace, id), req, &info)
	return info, err
}
