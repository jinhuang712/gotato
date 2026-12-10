package client

import (
	"context"
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
)

// MCPServers lists the MCP servers by name, with how each stands, the
// problems of the file that names them, and its path.
func (c *Client) MCPServers(ctx context.Context) (contract.MCPServerList, error) {
	var out contract.MCPServerList
	err := c.call(ctx, http.MethodGet, contract.RouteMCPServers, nil, &out)
	return out, err
}

// PutMCPServer adds an MCP server, or replaces the one of its name, and
// answers how it stands. The next Run has its tools.
func (c *Client) PutMCPServer(ctx context.Context, s contract.MCPServer) (contract.MCPServerInfo, error) {
	var out contract.MCPServerInfo
	err := c.call(ctx, http.MethodPost, contract.RouteMCPServers, s, &out)
	return out, err
}

// ChangeMCPServer changes an MCP server, such as turning it off or on, each
// part only when the change gives it.
func (c *Client) ChangeMCPServer(ctx context.Context, name string, change contract.ChangeMCPServer) (contract.MCPServerInfo, error) {
	var out contract.MCPServerInfo
	err := c.call(ctx, http.MethodPost, pathOf(contract.RouteMCPServer, name), change, &out)
	return out, err
}

// RemoveMCPServer takes an MCP server out. A Run in flight keeps it until it
// ends.
func (c *Client) RemoveMCPServer(ctx context.Context, name string) error {
	return c.call(ctx, http.MethodDelete, pathOf(contract.RouteMCPServer, name), nil, nil)
}

// CheckMCPServer connects an MCP server and lists its tools now, bounded by
// the connect timeout, and answers how it stands: connected with its tools,
// or failed with the error.
func (c *Client) CheckMCPServer(ctx context.Context, name string) (contract.MCPServerInfo, error) {
	var out contract.MCPServerInfo
	err := c.call(ctx, http.MethodPost, pathOf(contract.RouteCheckMCPServer, name), nil, &out)
	return out, err
}
