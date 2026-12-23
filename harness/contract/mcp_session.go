package contract

// RouteSessionMCPServers answers GET with the SessionMCPServerList of the
// Session {id}, and POST (SetSessionMCPServer) with the list once a server is
// turned off or on for that Session alone. MCPFile stays as it is, and no other
// Session changes. A server that is off for a Session takes no more calls of
// it: a Run that goes loses its tools at its next Turn.
const RouteSessionMCPServers = "/daemon/v1/sessions/{id}/mcp-servers"

// SessionMCPServerList is the MCP servers of the Daemon as one Session has
// them, by name.
type SessionMCPServerList struct {
	Servers []SessionMCPServer `json:"servers"`
}

// SessionMCPServer is one server as a Session has it.
type SessionMCPServer struct {
	MCPServerInfo

	// Off says the server is turned off for this Session. A server that is
	// Disabled is off for every Session, whatever Off says.
	Off bool `json:"off,omitempty"`
	// Told is about how many tokens the definitions the model was told of take
	// of its context, by the tool's name. The line that stands for a server with
	// too many tools to define is under the empty name. What was told stays in
	// the context after the server is turned off, until a compaction.
	Told map[string]int `json:"told,omitempty"`
	// Process is what a stdio server's process takes, nil while none runs and
	// for a server reached over HTTP.
	Process *MCPProcess `json:"process,omitempty"`
}

// SetSessionMCPServer is the body of POST RouteSessionMCPServers.
type SetSessionMCPServer struct {
	Name string `json:"name"`
	Off  bool   `json:"off"`
}
