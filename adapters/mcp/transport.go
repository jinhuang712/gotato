package mcp

import (
	"context"
	"net/http"
	"os/exec"
	"sync"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// HTTPOption configures StreamableHTTP.
type HTTPOption func(*httpConfig)

type httpConfig struct {
	client *http.Client
}

// WithHTTPClient sets the HTTP client of a streamable HTTP transport, for
// timeouts, a proxy, or a RoundTripper that adds an Authorization header. Do
// not set http.Client.Timeout: it cuts the standalone SSE stream. Use
// Transport.ResponseHeaderTimeout and the Run's context instead.
func WithHTTPClient(client *http.Client) HTTPOption {
	return func(c *httpConfig) { c.client = client }
}

// StreamableHTTP connects to an MCP endpoint over streamable HTTP. Gotato uses
// it statelessly: no state of the server is kept for a Gotato Session, so any
// Instance can make any call.
func StreamableHTTP(endpoint string, options ...HTTPOption) Transport {
	var cfg httpConfig
	for _, option := range options {
		if option != nil {
			option(&cfg)
		}
	}
	return func() sdk.Transport {
		return &sdk.StreamableClientTransport{
			Endpoint:   endpoint,
			HTTPClient: cfg.client,
		}
	}
}

// StdioCommand starts a command and speaks MCP over its stdin and stdout. The
// subprocess belongs to the ToolSet and is shared by its Sessions. newCmd is
// called at every connect and must return a new *exec.Cmd, which also sets the
// command's environment and working directory:
//
//	mcp.StdioCommand(func() *exec.Cmd { return exec.Command("server", "--stdio") })
//
// On Unix the command leads a process group of its own, unless newCmd set
// SysProcAttr, and what it started ends with the connection.
func StdioCommand(newCmd func() *exec.Cmd) Transport {
	return func() sdk.Transport { return &commandTransport{sdk.CommandTransport{Command: newCmd()}} }
}

// commandTransport is the SDK's, with the end of what the command started.
type commandTransport struct{ sdk.CommandTransport }

// Connect implements sdk.Transport.
func (t *commandTransport) Connect(ctx context.Context) (sdk.Connection, error) {
	grouped := ownGroup(t.Command)
	conn, err := t.CommandTransport.Connect(ctx)
	if err != nil || !grouped {
		return conn, err
	}
	end := sync.OnceFunc(func() { endGroup(t.Command.Process.Pid) })
	return &groupConnection{Connection: conn, end: end}, nil
}

// groupConnection is a connection to the command that leads a process group.
type groupConnection struct {
	sdk.Connection

	end func()
}

// Close implements sdk.Connection.
func (c *groupConnection) Close() error {
	err := c.Connection.Close()
	// [LIVENESS] a launcher such as npx does the server's work in a child, which the SDK does not end.
	c.end()
	return err
}
