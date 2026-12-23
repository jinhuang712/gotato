package client

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Sessions returns the Sessions, most recently updated first.
func (c *Client) Sessions(ctx context.Context) ([]contract.SessionInfo, error) {
	out, err := c.ask[contract.SessionList](ctx, http.MethodGet, contract.RouteSessions, nil)
	return out.Sessions, err
}

// SessionsPage returns one page of Sessions, most recently updated first.
// Limit <= 0 uses the server default.
func (c *Client) SessionsPage(ctx context.Context, limit int, cursor string) (contract.SessionList, error) {
	size := ""
	if limit > 0 {
		size = strconv.Itoa(limit)
	}
	return c.ask[contract.SessionList](ctx, http.MethodGet, withQuery(contract.RouteSessions, given("limit", size, "cursor", cursor)), nil)
}

// Search returns the Sessions whose title or conversation holds the text of
// q, most recently updated first.
func (c *Client) Search(ctx context.Context, q contract.SearchQuery) (contract.SearchResult, error) {
	query := given("by", q.By)
	// The text is always sent: the Daemon is the one that refuses an empty one.
	query.Set("q", q.Text)
	return c.ask[contract.SearchResult](ctx, http.MethodGet, withQuery(contract.RouteSearch, query), nil)
}

// Session returns one Session's metadata and status by ID.
func (c *Client) Session(ctx context.Context, session string) (contract.SessionInfo, error) {
	return c.ask[contract.SessionInfo](ctx, http.MethodGet, pathOf(contract.RouteSession, session), nil)
}

// NewSession creates a Session and returns it.
func (c *Client) NewSession(ctx context.Context, s contract.NewSession) (contract.SessionInfo, error) {
	return c.ask[contract.SessionInfo](ctx, http.MethodPost, contract.RouteSessions, s)
}

// Fork makes a new Session from a copy of the Session's history and returns
// it.
func (c *Client) Fork(ctx context.Context, session string, f contract.Fork) (contract.SessionInfo, error) {
	return c.ask[contract.SessionInfo](ctx, http.MethodPost, pathOf(contract.RouteFork, session), f)
}

// Rename gives the Session the title the person chose. The Agent's later
// reports do not replace it.
func (c *Client) Rename(ctx context.Context, session, title string) error {
	return c.call(ctx, http.MethodPost, pathOf(contract.RouteTitle, session), contract.Rename{Title: title})
}

// SetSessionWorkspace assigns, switches, or detaches a Session's bound folder
// or named Workspace between Runs.
func (c *Client) SetSessionWorkspace(ctx context.Context, id string, req contract.SetSessionWorkspace) (contract.SessionInfo, error) {
	return c.ask[contract.SessionInfo](ctx, http.MethodPost, pathOf(contract.RouteSessionWorkspace, id), req)
}

// SessionMCPServers returns the MCP servers as the Session has them, by name.
func (c *Client) SessionMCPServers(ctx context.Context, session string) ([]contract.SessionMCPServer, error) {
	out, err := c.ask[contract.SessionMCPServerList](ctx, http.MethodGet, pathOf(contract.RouteSessionMCPServers, session), nil)
	return out.Servers, err
}

// SetSessionMCPServer turns an MCP server off or on for the Session alone, and
// returns the servers as it then has them.
func (c *Client) SetSessionMCPServer(ctx context.Context, session string, set contract.SetSessionMCPServer) ([]contract.SessionMCPServer, error) {
	out, err := c.ask[contract.SessionMCPServerList](ctx, http.MethodPost, pathOf(contract.RouteSessionMCPServers, session), set)
	return out.Servers, err
}

// Delete deletes the Session and its Record.
func (c *Client) Delete(ctx context.Context, session string) error {
	return c.call(ctx, http.MethodDelete, pathOf(contract.RuntimeRouteSession, session), nil)
}
