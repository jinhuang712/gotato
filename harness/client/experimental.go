package client

import (
	"context"
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Experimental returns the Daemon's experimental feature flags.
func (c *Client) Experimental(ctx context.Context) (contract.ExperimentalState, error) {
	var out contract.ExperimentalState
	err := c.call(ctx, http.MethodGet, contract.RouteExperimental, nil, &out)
	return out, err
}

// SetExperimental updates one or more experimental feature flags on the Daemon.
func (c *Client) SetExperimental(ctx context.Context, req contract.SetExperimental) (contract.ExperimentalState, error) {
	var out contract.ExperimentalState
	err := c.call(ctx, http.MethodPost, contract.RouteExperimental, req, &out)
	return out, err
}
