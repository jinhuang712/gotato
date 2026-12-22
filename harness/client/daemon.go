package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Status returns what the Daemon says about itself.
func (c *Client) Status(ctx context.Context) (contract.Status, error) {
	var out contract.Status
	err := c.call(ctx, http.MethodGet, contract.RouteStatus, nil, &out)
	return out, err
}

// Catalog returns what a new Run in workspace would be built from.
func (c *Client) Catalog(ctx context.Context, workspace string) (contract.Catalog, error) {
	path := contract.RouteCatalog
	if workspace != "" {
		path += "?" + url.Values{"workspace": {workspace}}.Encode()
	}
	var out contract.Catalog
	err := c.call(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// Sessions returns the Sessions, most recently updated first.
func (c *Client) Sessions(ctx context.Context) ([]contract.SessionInfo, error) {
	var out contract.SessionList
	err := c.call(ctx, http.MethodGet, contract.RouteSessions, nil, &out)
	return out.Sessions, err
}

// Session returns one Session's metadata and status by ID.
func (c *Client) Session(ctx context.Context, session string) (contract.SessionInfo, error) {
	var out contract.SessionInfo
	err := c.call(ctx, http.MethodGet, pathOf(contract.RouteSession, session), nil, &out)
	return out, err
}

// SessionsPage returns one page of Sessions, most recently updated first.
// Limit <= 0 uses the server default.
func (c *Client) SessionsPage(ctx context.Context, limit int, cursor string) (contract.SessionList, error) {
	query := url.Values{}
	if limit > 0 {
		query.Set("limit", strconv.Itoa(limit))
	}
	if cursor != "" {
		query.Set("cursor", cursor)
	}
	path := contract.RouteSessions
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	var out contract.SessionList
	err := c.call(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// Search returns the Sessions whose title or conversation holds the text of
// q, most recently updated first.
func (c *Client) Search(ctx context.Context, q contract.SearchQuery) (contract.SearchResult, error) {
	query := url.Values{"q": {q.Text}}
	if q.By != "" {
		query.Set("by", q.By)
	}
	var out contract.SearchResult
	err := c.call(ctx, http.MethodGet, contract.RouteSearch+"?"+query.Encode(), nil, &out)
	return out, err
}

// NewSession creates a Session and returns it.
func (c *Client) NewSession(ctx context.Context, s contract.NewSession) (contract.SessionInfo, error) {
	var out contract.SessionInfo
	err := c.call(ctx, http.MethodPost, contract.RouteSessions, s, &out)
	return out, err
}

// Prompt starts a Run of the Session on the Daemon's side. It returns once the
// Run is admitted; the Run's Events arrive on the Session's stream.
func (c *Client) Prompt(ctx context.Context, session string, p contract.Prompt) error {
	return c.call(ctx, http.MethodPost, pathOf(contract.RoutePrompt, session), p, nil)
}

// Pause asks the Session's Run, and the helpers it depends on, to pause. It
// returns once the pause is accepted: work in flight can finish first, and
// SessionInfo.Pause says how far the pause is.
func (c *Client) Pause(ctx context.Context, session string) error {
	return c.call(ctx, http.MethodPost, pathOf(contract.RoutePause, session), nil, nil)
}

// Resume lifts the pause Pause made, so the same Run goes on. It sends no
// prompt and starts no Run.
func (c *Client) Resume(ctx context.Context, session string) error {
	return c.call(ctx, http.MethodPost, pathOf(contract.RouteResume, session), nil, nil)
}

// Send sends a message to the Session: into the queue of a Run in flight, or
// as the start of a Run of its own.
func (c *Client) Send(ctx context.Context, session string, m contract.Message) (contract.Sent, error) {
	var out contract.Sent
	err := c.call(ctx, http.MethodPost, pathOf(contract.RouteMessages, session), m, &out)
	return out, err
}

// Withdraw takes back a Steer or a FollowUp that waits for the Session's Run,
// and returns its text. It fails with invalid_state when the message does not
// wait any more.
func (c *Client) Withdraw(ctx context.Context, session, message string) (contract.Withdrawn, error) {
	var out contract.Withdrawn
	path := strings.Replace(pathOf(contract.RouteMessage, session), "{message}", url.PathEscape(message), 1)
	err := c.call(ctx, http.MethodDelete, path, nil, &out)
	return out, err
}

// Fork makes a new Session from a copy of the Session's history and returns
// it.
func (c *Client) Fork(ctx context.Context, session string, f contract.Fork) (contract.SessionInfo, error) {
	var out contract.SessionInfo
	err := c.call(ctx, http.MethodPost, pathOf(contract.RouteFork, session), f, &out)
	return out, err
}

// Tasks returns the background tasks, newest first.
func (c *Client) Tasks(ctx context.Context) ([]contract.TaskInfo, error) {
	var out contract.TaskList
	err := c.call(ctx, http.MethodGet, contract.RouteTasks, nil, &out)
	return out.Tasks, err
}

// SessionMCPServers returns the MCP servers as the Session has them, by name.
func (c *Client) SessionMCPServers(ctx context.Context, session string) ([]contract.SessionMCPServer, error) {
	var out contract.SessionMCPServerList
	err := c.call(ctx, http.MethodGet, pathOf(contract.RouteSessionMCPServers, session), nil, &out)
	return out.Servers, err
}

// SetSessionMCPServer turns an MCP server off or on for the Session alone, and
// returns the servers as it then has them.
func (c *Client) SetSessionMCPServer(ctx context.Context, session string, set contract.SetSessionMCPServer) ([]contract.SessionMCPServer, error) {
	var out contract.SessionMCPServerList
	err := c.call(ctx, http.MethodPost, pathOf(contract.RouteSessionMCPServers, session), set, &out)
	return out.Servers, err
}

// Helpers returns the helpers the Session spawned, the oldest first, with what
// each used.
func (c *Client) Helpers(ctx context.Context, session string) ([]contract.Helper, error) {
	var out contract.HelperList
	err := c.call(ctx, http.MethodGet, pathOf(contract.RouteHelpers, session), nil, &out)
	return out.Helpers, err
}

// StopTask stops the background task id.
func (c *Client) StopTask(ctx context.Context, id string) error {
	return c.call(ctx, http.MethodPost, pathOf(contract.RouteStopTask, id), nil, nil)
}

// TaskOutput returns what the background task id wrote, from the byte from on,
// or from as far back from the end as a negative from says. The answer covers
// at most limit bytes, or contract.MaxTaskOutput with limit 0; the output goes
// on at its Next. It fails with contract.CodeOutputGone when the log was
// removed.
func (c *Client) TaskOutput(ctx context.Context, id string, from int64, limit int) (contract.TaskOutput, error) {
	query := url.Values{"from": {strconv.FormatInt(from, 10)}}
	if limit != 0 {
		query.Set("max", strconv.Itoa(limit))
	}
	var out contract.TaskOutput
	err := c.call(ctx, http.MethodGet, pathOf(contract.RouteTaskOutput, id)+"?"+query.Encode(), nil, &out)
	return out, err
}

// Schedules returns the active and recorded schedules, newest first.
func (c *Client) Schedules(ctx context.Context) ([]contract.ScheduleInfo, error) {
	var out contract.ScheduleList
	err := c.call(ctx, http.MethodGet, contract.RouteSchedules, nil, &out)
	return out.Schedules, err
}

// DeleteSchedule cancels and removes the schedule id.
func (c *Client) DeleteSchedule(ctx context.Context, id string) error {
	return c.call(ctx, http.MethodDelete, pathOf(contract.RouteSchedule, id), nil, nil)
}

// Shutdown asks the Daemon to drain and end.
func (c *Client) Shutdown(ctx context.Context) error {
	return c.call(ctx, http.MethodPost, contract.RouteShutdown, nil, nil)
}

// Rename gives the Session the title the person chose. The Agent's later
// reports do not replace it.
func (c *Client) Rename(ctx context.Context, session, title string) error {
	return c.call(ctx, http.MethodPost, pathOf(contract.RouteTitle, session), contract.Rename{Title: title}, nil)
}
