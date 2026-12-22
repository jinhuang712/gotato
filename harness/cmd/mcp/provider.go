// Package mcp is the optional MCP extension of a harness: it gives every Agent
// the tools of the MCP servers the person names in contract.MCPFile, or of
// those a Store keeps, and serves the routes that manage them. A program that
// wants it hands a Provider to harness.Config, local.Config or cli.Command, and
// one that does not links no MCP code.
//
// The servers, their connections and their processes are those of mcppool.
package mcp

import (
	"cmp"
	"context"
	"slices"

	"github.com/jinhuang712/gotato/harness"
	"github.com/jinhuang712/gotato/harness/cmd/mcp/mcppool"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// Provider gives a Harness the MCP servers of a Pool, which it owns.
//
// [CONTRACT] beside harness.ToolProvider, a Harness looks for Servers, Processes and Mount by their signatures; without one of them it shows no MCP server and serves no route of them.
type Provider struct {
	pool *mcppool.Pool
}

var _ harness.ToolProvider = (*Provider)(nil)

// New returns a Provider of the servers cfg names. It reads nothing and starts
// no server until it is asked.
func New(cfg mcppool.Config) *Provider { return &Provider{pool: mcppool.New(cfg)} }

// NewToolProvider is New for the person's configuration directory, in the form
// cli.Command takes it.
func NewToolProvider(globalDir string) harness.ToolProvider {
	return New(mcppool.Config{Dir: globalDir})
}

// Name implements harness.ToolProvider.
func (p *Provider) Name() string { return contract.ExtensionMCP }

// Pin implements harness.ToolProvider.
func (p *Provider) Pin() (harness.ToolPin, bool) {
	sets, release := p.pool.Pin()
	changed := p.pool.TakeChanged()
	if len(sets) == 0 {
		release()
		// [CONTRACT] a nil *pin in the interface would not be nil, and the Run would hold an empty pin.
		return nil, changed
	}
	held := &pin{names: make([]string, len(sets)), sets: make(map[string]models.ToolSet, len(sets)), release: release}
	for i, set := range sets {
		held.names[i] = set.Spec().Name
		held.sets[held.names[i]] = set
	}
	return held, changed
}

// Servers is every server by name, with how each stands. It starts none.
func (p *Provider) Servers() []contract.MCPServerInfo { return p.pool.List().Servers }

// Processes is what the process of each running server uses, by name.
func (p *Provider) Processes(ctx context.Context) map[string]contract.MCPProcess {
	return p.pool.Processes(ctx)
}

// Close implements harness.ToolProvider.
func (p *Provider) Close() error { return p.pool.Close() }

// pin is the servers of one admitted Run. It does not change once it is made.
type pin struct {
	names   []string
	sets    map[string]models.ToolSet
	release func()
}

// Names implements harness.ToolPin.
func (p *pin) Names() []string { return p.names }

// List implements harness.ToolPin. The Pool keeps the error of a server that
// fails, for the list of the servers.
func (p *pin) List(ctx context.Context, name string) harness.ToolServer {
	set, ok := p.sets[name]
	if !ok {
		return harness.ToolServer{Name: name}
	}
	tools, err := set.Tools(ctx)
	if err != nil {
		return harness.ToolServer{Name: name}
	}
	return harness.ToolServer{Name: name, Description: set.Spec().Description, Tools: qualified(name, tools)}
}

// Release implements harness.ToolPin.
func (p *pin) Release() { p.release() }

// qualified names tools for the server they are of, in the order of the names.
func qualified(server string, tools []models.Tool) []models.Tool {
	named := make([]tool, len(tools))
	for i, inner := range tools {
		spec := inner.Spec()
		id := server + "." + spec.ID
		named[i] = tool{inner: inner, own: spec.ID, spec: spec}
		named[i].spec.ID, named[i].spec.Name = id, id
	}
	slices.SortFunc(named, func(a, b tool) int { return cmp.Compare(a.spec.ID, b.spec.ID) })
	out := make([]models.Tool, len(named))
	for i, t := range named {
		out[i] = t
	}
	return out
}

// tool is a tool of an MCP server under its qualified name.
type tool struct {
	inner models.Tool
	own   string
	spec  models.ToolSpec
}

// Spec implements models.Tool.
func (t tool) Spec() models.ToolSpec { return t.spec }

// Execute implements models.Tool: the server is asked for the tool by the name
// it gave it.
func (t tool) Execute(ctx context.Context, use models.ToolUse, progress models.ToolProgressFunc) (models.ToolResult, error) {
	use.ToolID = t.own
	return t.inner.Execute(ctx, use, progress)
}
