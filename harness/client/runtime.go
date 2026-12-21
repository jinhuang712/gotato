package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/runtime/record"
)

// health is the answer of contract.RuntimeRouteHealth.
type health struct {
	OK bool `json:"ok"`
}

// Healthy reports whether the Daemon answers its health check.
func (c *Client) Healthy(ctx context.Context) bool {
	var out health
	return c.call(ctx, http.MethodGet, contract.RuntimeRouteHealth, nil, &out) == nil && out.OK
}

// Ready reports whether the Daemon is ready to admit new work.
func (c *Client) Ready(ctx context.Context) bool {
	var out health
	return c.call(ctx, http.MethodGet, contract.RuntimeRouteReady, nil, &out) == nil && out.OK
}

// Abort stops the Run of the Session.
func (c *Client) Abort(ctx context.Context, session string) error {
	return c.call(ctx, http.MethodPost, pathOf(contract.RuntimeRouteAbort, session), nil, nil)
}

// Delete deletes the Session and its Record.
func (c *Client) Delete(ctx context.Context, session string) error {
	return c.call(ctx, http.MethodDelete, pathOf(contract.RuntimeRouteSession, session), nil, nil)
}

// Compact compacts the Session's history now, with the Daemon's policy.
func (c *Client) Compact(ctx context.Context, session string) error {
	return c.call(ctx, http.MethodPost, pathOf(contract.RuntimeRouteCompact, session), json.RawMessage("{}"), nil)
}

// Context returns what the model would receive on the Session's next Turn.
func (c *Client) Context(ctx context.Context, session string) (record.Report, error) {
	var out record.Report
	err := c.call(ctx, http.MethodGet, pathOf(contract.RuntimeRouteContext, session), nil, &out)
	return out, err
}

// streamPath is the path of a Session's stream from a Position.
func streamPath(session string, from Position) string {
	query := url.Values{}
	if from.After > 0 {
		query.Set("after", formatUint(from.After))
	}
	if from.Epoch != "" {
		query.Set("record_epoch", from.Epoch)
	}
	path := pathOf(contract.RuntimeRouteStream, session)
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	return path
}
