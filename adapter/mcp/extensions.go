package mcp

import sdk "github.com/modelcontextprotocol/go-sdk/mcp"

// This file holds the package's extension points: its Seams, the interfaces and
// function types a team implements to replace a default, with the values they
// are given (decision 058). gotato/extensionpoints_test.go fails when an
// exported interface or function type is declared in another file and is not
// listed there with a reason.

// Transport makes a fresh SDK transport each time the ToolSet connects, since
// a transport (a subprocess, say) cannot be used twice.
type Transport func() sdk.Transport
