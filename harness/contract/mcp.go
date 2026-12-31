package contract

import "strings"

// MCPFile is the file in the configuration directory that names the MCP
// servers whose tools every Agent of the Daemon has, in the form the servers'
// own READMEs show: {"mcpServers": {"<name>": {...}}}. A missing file names
// none. It is compared again when a Run is admitted. Only this file is read,
// never one in a folder a Session works in, so a cloned repository cannot make
// the Daemon start a command.
const MCPFile = "mcp.json"

// ExtensionMCP is in Status.Extensions of a Daemon that has MCP servers. One
// without it reads no MCPFile, and answers the routes below with 404.
const ExtensionMCP = "mcp"

// The routes of the MCP servers. Each change rewrites MCPFile whole and keeps
// every other entry and key as it was; a Run admitted after it uses the file
// as it then stands, and a Run in flight keeps the servers it started with.
// The pattern's {id} is the server's name. No route ever answers with the
// value of an env or a header.
const (
	// RouteMCPServers answers GET with an MCPServerList, and POST (MCPServer)
	// with the MCPServerInfo of the server it added, or replaced when one of
	// that name was there.
	RouteMCPServers = "/daemon/v1/mcp-servers"
	// RouteMCPServer answers POST (ChangeMCPServer) with the MCPServerInfo of
	// the server {id} once it is changed, and DELETE with 204 once it is
	// removed from MCPFile.
	RouteMCPServer = "/daemon/v1/mcp-servers/{id}"
	// RouteCheckMCPServer answers POST with the MCPServerInfo of the server
	// {id} after it connected and listed its tools, or failed to, bounded by
	// the connect timeout. A server that is off starts nothing.
	RouteCheckMCPServer = "/daemon/v1/mcp-servers/{id}/check"
)

// MCPKind is how the Daemon reaches an MCP server.
type MCPKind string

// The kinds of an MCP server.
const (
	// MCPKindStdio is a command the Daemon starts, spoken to over its stdin
	// and stdout.
	MCPKindStdio MCPKind = "stdio"
	// MCPKindHTTP is an endpoint spoken to over streamable HTTP.
	MCPKindHTTP MCPKind = "http"
)

// MCPState is where an MCP server stands now.
type MCPState string

// The states of an MCP server.
const (
	// MCPStateOff is a server the person turned off: it gives no tools and
	// starts no process.
	MCPStateOff MCPState = "off"
	// MCPStateIdle is a server not started, or stopped after no Run held it
	// for a while. The next Run starts it.
	MCPStateIdle MCPState = "idle"
	// MCPStateConnected is a server whose last connect and listing answered.
	MCPStateConnected MCPState = "connected"
	// MCPStateFailed is a server whose last connect or listing failed; its
	// Error says why. A Run goes on without its tools.
	MCPStateFailed MCPState = "failed"
)

// MCPKey is what an MCP server waits for from a person: its key.
type MCPKey string

// What can be wrong with the key of an MCP server.
const (
	// MCPKeyMissing is a server with no key: its definition names one in Env or
	// Headers and leaves it blank, or its endpoint asked for one that the
	// definition does not name.
	MCPKeyMissing MCPKey = "missing"
	// MCPKeyRefused is a server whose endpoint refused its key at the last
	// connect. That of a stdio server refuses in words of its own, so such a
	// server is never one.
	MCPKeyRefused MCPKey = "refused"
)

// MCPServer is one server as MCPFile holds it, and the body of POST
// RouteMCPServers. It has a Command or a URL, never both.
type MCPServer struct {
	// Name is the key of the server in MCPFile, and the first part of the ID
	// of each of its tools: letters, digits, '_' and '-', at most 32.
	Name string `json:"name"`
	// Command and Args start a stdio server, with the Daemon's environment
	// and Env.
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	// URL is the endpoint of a streamable HTTP server, sent Headers on every
	// request.
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	// Disabled turns the server off and keeps it in the file.
	Disabled bool `json:"disabled,omitempty"`
	// DisabledTools are the tools of the server that are turned off, by the
	// name the server gives them: no Agent is given one.
	DisabledTools []string `json:"disabled_tools,omitempty"`
}

// MCPServerInfo is one server as the Daemon shows it. It holds the names of
// its environment and of its headers, never their values, which can be keys.
type MCPServerInfo struct {
	Name    string   `json:"name"`
	Kind    MCPKind  `json:"kind"`
	Command string   `json:"command,omitempty"`
	Args    []string `json:"args,omitempty"`
	URL     string   `json:"url,omitempty"`
	// EnvNames and HeaderNames are the names the entry sets, sorted.
	EnvNames    []string `json:"env_names,omitempty"`
	HeaderNames []string `json:"header_names,omitempty"`
	Disabled    bool     `json:"disabled,omitempty"`
	State       MCPState `json:"state"`
	// Key is set while the server waits for a key, which ChangeMCPServer takes;
	// empty for one that is off, and for one whose definition holds several.
	Key MCPKey `json:"key,omitempty"`
	// Error says why the last connect or listing failed, when State is
	// MCPStateFailed. It does not say the Name again.
	Error string `json:"error,omitempty"`
	// Tools are the tools the server listed at its last connect, by the name
	// the server gives them; empty before it ever connected.
	Tools []MCPTool `json:"tools,omitempty"`
	// Tokens is about how much of a model's context the definitions of the
	// server's tools take together, without those that are off. The model is
	// told of a server with many tools by one line, and then takes less.
	Tokens int `json:"tokens"`
}

// MCPProcess is what the process of a stdio server takes of the machine the
// Daemon runs on, with all it started, as the system's ps gives it. Every
// Session shares the process.
type MCPProcess struct {
	PID         int   `json:"pid"`
	MemoryBytes int64 `json:"memory_bytes"`
	// CPUPercent is a share of one core, so work on several can pass 100.
	CPUPercent float64 `json:"cpu_percent"`
}

// MCPTool is one tool of an MCP server.
type MCPTool struct {
	Name string `json:"name"`
	// Description is the first line of the server's description of it.
	Description string `json:"description,omitempty"`
	// Disabled says the tool is turned off: no Agent is given it.
	Disabled bool `json:"disabled,omitempty"`
	// Tokens is about how much of a model's context the tool's definition
	// takes: its ID, its description and its input schema.
	Tokens int `json:"tokens"`
}

// MCPServerList is the answer of GET RouteMCPServers, by name.
type MCPServerList struct {
	Servers []MCPServerInfo `json:"servers"`
	// Problems are what is wrong in the file; the entries that are right
	// still count.
	Problems []Problem `json:"problems,omitempty"`
	// Path is the path of MCPFile; empty when the Daemon has no
	// configuration directory.
	Path string `json:"path,omitempty"`
}

// ChangeMCPServer is the body of POST RouteMCPServer. Each part is changed
// only when it is given.
type ChangeMCPServer struct {
	// Disabled turns the server off, or on again.
	Disabled *bool `json:"disabled,omitempty"`
	// Tools turns each tool it names on, with true, or off, with false; a
	// tool it does not name stays as it is.
	Tools map[string]bool `json:"tools,omitempty"`
	// Key is the server's key, as its maker gave it. The Daemon puts it where the
	// definition keeps the key: in the variable or the header of Env or Headers
	// that is named like one, or in Authorization when a server of a URL names
	// none. A blank one takes the key away and leaves the name.
	Key *string `json:"key,omitempty"`
	// Secrets are new values of Env, or of Headers for a server of a URL, by
	// name; one it does not name stays as it is. The Daemon gives them to the
	// place that keeps the definitions, in the stead of Key, and no Client sends
	// them.
	Secrets map[string]string `json:"-"`
}

// MCPToolID is the ID a tool of an MCP server is called by.
func MCPToolID(server, tool string) string { return server + "." + tool }

// MCPToolOf reads the ID of a tool call: the MCP server and the tool of that
// server, and ok when the ID is one of an MCP server's tools (MCPToolID). A
// server's name holds no dot; the Daemon's own tools have none either, apart
// from those that load a skill (SkillOf).
func MCPToolOf(toolID string) (server, tool string, ok bool) {
	server, tool, ok = strings.Cut(toolID, ".")
	if !ok || server == "" || tool == "" || server == SkillGroup {
		return "", "", false
	}
	return server, tool, true
}
