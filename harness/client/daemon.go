package client

import (
	"context"
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
)

// health is the answer of contract.RuntimeRouteHealth and of
// contract.RuntimeRouteReady.
type health struct {
	OK bool `json:"ok"`
}

// Status returns what the Daemon says about itself.
func (c *Client) Status(ctx context.Context) (contract.Status, error) {
	return c.ask[contract.Status](ctx, http.MethodGet, contract.RouteStatus, nil)
}

// Healthy reports whether the Daemon answers its health check.
func (c *Client) Healthy(ctx context.Context) bool {
	out, err := c.ask[health](ctx, http.MethodGet, contract.RuntimeRouteHealth, nil)
	return err == nil && out.OK
}

// Ready reports whether the Daemon is ready to admit new work.
func (c *Client) Ready(ctx context.Context) bool {
	out, err := c.ask[health](ctx, http.MethodGet, contract.RuntimeRouteReady, nil)
	return err == nil && out.OK
}

// Experimental returns the Daemon's experimental feature flags.
func (c *Client) Experimental(ctx context.Context) (contract.ExperimentalState, error) {
	return c.ask[contract.ExperimentalState](ctx, http.MethodGet, contract.RouteExperimental, nil)
}

// SetExperimental updates one or more experimental feature flags on the Daemon.
func (c *Client) SetExperimental(ctx context.Context, req contract.SetExperimental) (contract.ExperimentalState, error) {
	return c.ask[contract.ExperimentalState](ctx, http.MethodPost, contract.RouteExperimental, req)
}

// Shutdown asks the Daemon to drain and end.
func (c *Client) Shutdown(ctx context.Context) error {
	return c.call(ctx, http.MethodPost, contract.RouteShutdown, nil)
}
