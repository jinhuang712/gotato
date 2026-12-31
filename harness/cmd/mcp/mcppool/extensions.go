package mcppool

import "github.com/jinhuang712/gotato/harness/contract"

// Store keeps the definitions of the MCP servers of a Pool: the person's
// contract.MCPFile, or another place, such as the database of a service. The
// Pool checks and copies every definition it reads or puts, so a Store does
// neither.
type Store interface {
	// Load is every definition by the name of its server. The problems are
	// what could not be read of them. With an error nothing is known of the
	// servers, and the Pool goes on with those it has.
	//
	// [SECURITY] the person reads the problems but never the error, which can hold the address or the password of a database.
	Load() (servers map[string]contract.MCPServer, problems []contract.Problem, err error)
	// Put adds a definition, or replaces the one of its name whole.
	Put(s contract.MCPServer) error
	// Change changes the parts of a definition that c gives, and answers
	// ErrNotFound when there is none of the name. A key comes in the Secrets of
	// c, never in its Key.
	Change(name string, c contract.ChangeMCPServer) error
	// Remove takes a definition away, and answers ErrNotFound when there is
	// none of the name.
	Remove(name string) error
}
