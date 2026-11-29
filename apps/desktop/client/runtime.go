package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/jinhuang712/gotato/record"
)

// The runtime's routes the Daemon serves.
const (
	routeHealth  = "/healthz"
	routeSession = "/v1/sessions/{id}"
	routeAbort   = "/v1/sessions/{id}/abort"
	routeCompact = "/v1/sessions/{id}/compact"
	routeContext = "/v1/sessions/{id}/context"
	routeStream  = "/v1/sessions/{id}/stream"
)

// health is the answer of routeHealth.
type health struct {
	OK bool `json:"ok"`
}

// Healthy reports whether the Daemon answers its health check.
func (c *Client) Healthy(ctx context.Context) bool {
	var out health
	return c.call(ctx, http.MethodGet, routeHealth, nil, &out) == nil && out.OK
}

// Abort stops the Run of the Session.
func (c *Client) Abort(ctx context.Context, session string) error {
	return c.call(ctx, http.MethodPost, pathOf(routeAbort, session), nil, nil)
}

// Delete deletes the Session and its Record.
func (c *Client) Delete(ctx context.Context, session string) error {
	return c.call(ctx, http.MethodDelete, pathOf(routeSession, session), nil, nil)
}

// Compact compacts the Session's history now, with the Daemon's policy.
func (c *Client) Compact(ctx context.Context, session string) error {
	return c.call(ctx, http.MethodPost, pathOf(routeCompact, session), json.RawMessage("{}"), nil)
}

// Context returns what the model would receive on the Session's next Turn.
func (c *Client) Context(ctx context.Context, session string) (record.Report, error) {
	var out record.Report
	err := c.call(ctx, http.MethodGet, pathOf(routeContext, session), nil, &out)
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
	path := pathOf(routeStream, session)
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	return path
}
