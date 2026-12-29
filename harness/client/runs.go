package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// Prompt starts a Run of the Session on the Daemon's side. It returns once the
// Run is admitted; the Run's Events arrive on the Session's stream.
func (c *Client) Prompt(ctx context.Context, session string, p contract.Prompt) error {
	return c.call(ctx, http.MethodPost, pathOf(contract.RoutePrompt, session), p)
}

// Send sends a message to the Session: into the queue of a Run in flight, or
// as the start of a Run of its own.
func (c *Client) Send(ctx context.Context, session string, m contract.Message) (contract.Sent, error) {
	return c.ask[contract.Sent](ctx, http.MethodPost, pathOf(contract.RouteMessages, session), m)
}

// Withdraw takes back a Steer or a FollowUp that waits for the Session's Run,
// and returns its text. It fails with invalid_state when the message does not
// wait any more.
func (c *Client) Withdraw(ctx context.Context, session, message string) (contract.Withdrawn, error) {
	return c.ask[contract.Withdrawn](ctx, http.MethodDelete, pathOf(contract.RouteMessage, session, message), nil)
}

// Pause asks the Session's Run, and the helpers it depends on, to pause. It
// returns once the pause is accepted: work in flight can finish first, and
// SessionInfo.Pause says how far the pause is.
func (c *Client) Pause(ctx context.Context, session string) error {
	return c.call(ctx, http.MethodPost, pathOf(contract.RoutePause, session), nil)
}

// Resume lifts the pause Pause made, so the same Run goes on. It sends no
// prompt and starts no Run.
func (c *Client) Resume(ctx context.Context, session string) error {
	return c.call(ctx, http.MethodPost, pathOf(contract.RouteResume, session), nil)
}

// Abort stops the Run of the Session.
func (c *Client) Abort(ctx context.Context, session string) error {
	return c.AbortRun(ctx, session, "")
}

// AbortRun stops the Session's Run only when the active Run matches runID
// (or any active Run when runID is empty).
func (c *Client) AbortRun(ctx context.Context, session string, runID models.RunID) error {
	path := pathOf(contract.RuntimeRouteAbort, session)
	if runID != "" {
		path += "?" + url.Values{contract.QueryRunID: {string(runID)}}.Encode()
	}
	return c.call(ctx, http.MethodPost, path, nil)
}

// Compact compacts the Session's history now, with the Daemon's policy.
func (c *Client) Compact(ctx context.Context, session string) error {
	return c.call(ctx, http.MethodPost, pathOf(contract.RuntimeRouteCompact, session), json.RawMessage("{}"))
}

// Context returns what the model would receive on the Session's next Turn.
func (c *Client) Context(ctx context.Context, session string) (record.Report, error) {
	return c.ask[record.Report](ctx, http.MethodGet, pathOf(contract.RuntimeRouteContext, session), nil)
}
