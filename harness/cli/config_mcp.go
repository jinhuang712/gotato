package cli

import (
	"context"
	"fmt"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

func mcpOperations() []operation {
	return []operation{
		{
			path: "config mcp list", effect: effectRead, out: object("servers problems?"),
			summary: "Inspect configured servers, tools and token estimates.",
			note:    "Tools come from the last listing. Token costs are estimates.",
			run: func(ctx context.Context, in *input) error {
				return in.ask(ctx, func(c *client.Client) (any, error) {
					list, err := c.MCPServers(ctx)
					for i := range list.Servers {
						list.Servers[i] = withoutConnection(list.Servers[i])
					}
					return list, err
				})
			},
		},
		putServerOperation(),
		{
			path: "config mcp remove", args: []argument{words("SERVER")}, effect: "remove", out: ok(), example: "notes",
			summary: "Delete a server definition.",
			note:    "Use config mcp off to keep its settings.",
			run: func(ctx context.Context, in *input) error {
				return in.change(ctx, func(c *client.Client) error { return c.RemoveMCPServer(ctx, in.arg(0)) })
			},
		},
		turnServerOperation("on", "Enable a configured server.", "Use config mcp check to test its connection."),
		turnServerOperation("off", "Disable a server and keep its settings.", "A run in progress keeps its tools."),
		{
			path: "config mcp check", args: []argument{words("SERVER")}, effect: "connect", out: object("name state"), example: "notes",
			summary: "Test a server connection.",
			note:    "May start a server or contact its URL. A failed connection exits 1 and says why, with secrets hidden.",
			run:     checkMCPServer,
		},
		{
			path: "config mcp key", args: []argument{oneOf("ACTION", "set", "remove"), words("SERVER")},
			effect: "edit", out: object("name state key?"), example: "set notes < key.txt",
			summary: "Set the key of a server from stdin or remove it.",
			note: "The key goes where the definition keeps it, in env or headers. " +
				"A person can enter it in Settings under MCP servers instead, which asks for one that is blank or refused.",
			describe: describeKey,
			run:      changeMCPKey,
		},
		turnToolOperation(),
	}
}

func putServerOperation() operation {
	return operation{
		path: "config mcp put", effect: "edit", out: object("name state"), example: "< server.json",
		summary: "Add or replace a server definition.",
		note: "Reads a complete JSON definition from stdin: name, and either command with args (a list) and env, or url with headers. " +
			"Keep keys in env or headers, and leave one blank that the person is to enter in Settings. Replaces the entry with the same name.",
		describe: func(m *manual) {
			m.IO["stdin"] = "one JSON definition: name, command, args, env, url, headers, disabled, disabled_tools"
		},
		run: func(ctx context.Context, in *input) error {
			server, err := readJSON[contract.MCPServer](in.stdin)
			if err != nil {
				return err
			}
			return in.askMCP(ctx, func(c *client.Client) (contract.MCPServerInfo, error) { return c.PutMCPServer(ctx, server) })
		},
	}
}

// turnServerOperation is config mcp on, or off.
func turnServerOperation(name, summary, note string) operation {
	return operation{
		path: "config mcp " + name, args: []argument{words("SERVER")}, effect: "edit", out: object("name state"), example: "notes",
		summary: summary, note: note,
		run: func(ctx context.Context, in *input) error {
			disabled := name == "off"
			return in.askMCP(ctx, func(c *client.Client) (contract.MCPServerInfo, error) {
				return c.ChangeMCPServer(ctx, in.arg(0), contract.ChangeMCPServer{Disabled: &disabled})
			})
		},
	}
}

func turnToolOperation() operation {
	return operation{
		path: "config mcp tool", args: []argument{oneOf("ACTION", "on", "off"), words("SERVER"), words("TOOL")},
		effect: "edit", out: object("name state"), example: "off notes search",
		summary: "Enable or disable one server tool.",
		note:    "Get exact names from config mcp list. Existing runs keep their tools.",
		run: func(ctx context.Context, in *input) error {
			change := contract.ChangeMCPServer{Tools: map[string]bool{in.arg(2): in.arg(0) == "on"}}
			return in.askMCP(ctx, func(c *client.Client) (contract.MCPServerInfo, error) {
				return c.ChangeMCPServer(ctx, in.arg(1), change)
			})
		},
	}
}

func changeMCPKey(ctx context.Context, in *input) error {
	key := ""
	if in.arg(0) == "set" {
		var err error
		if key, err = in.key(); err != nil {
			return err
		}
	}
	return in.askMCP(ctx, func(c *client.Client) (contract.MCPServerInfo, error) {
		return c.ChangeMCPServer(ctx, in.arg(1), contract.ChangeMCPServer{Key: &key})
	})
}

// mcpKeyWords say in a failed check what the server waits for.
var mcpKeyWords = map[contract.MCPKey]string{
	contract.MCPKeyMissing: ", and has no key",
	contract.MCPKeyRefused: ", and refused its key",
}

func checkMCPServer(ctx context.Context, in *input) error {
	server := in.arg(0)
	return in.askMCP(ctx, func(c *client.Client) (contract.MCPServerInfo, error) {
		info, err := c.CheckMCPServer(ctx, server)
		// [FAILURE-CLASS] the Daemon can answer successfully with a failed MCP connection.
		if err == nil && info.State == contract.MCPStateFailed {
			err = fmt.Errorf("MCP server %q failed to connect%s", server, mcpKeyWords[info.Key])
			// [SECURITY] the Daemon hides the values of env, headers and credentials in this text.
			if info.Error != "" {
				err = fmt.Errorf("%w: %s", err, info.Error)
			}
		}
		return info, err
	})
}

// askMCP is ask for how one server stands.
func (in *input) askMCP(ctx context.Context, question func(c *client.Client) (contract.MCPServerInfo, error)) error {
	return in.ask(ctx, func(c *client.Client) (any, error) {
		info, err := question(c)
		return withoutConnection(info), err
	})
}

// withoutConnection is info without what tells how the server is reached. Only a
// check says why a connection failed, for whoever repairs the server.
//
// [SECURITY] URLs and arguments can hold credentials, and connection errors can quote them.
func withoutConnection(info contract.MCPServerInfo) contract.MCPServerInfo {
	info.URL, info.Args, info.Error = "", nil, ""
	return info
}
