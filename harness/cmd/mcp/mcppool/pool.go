// Package mcppool keeps the MCP servers a Store names, which is the person's
// contract.MCPFile unless Config says another, one ToolSet each, shared by
// every Session of the Daemon. A Session never owns one.
//
// The definitions are compared when a Run is admitted (Pin), with no watcher and no
// reload command. A Run holds the servers from its admission to its end, so a
// server it may use is neither stopped nor closed under it.
// A definition that did not change keeps its ToolSet, and its connection or
// process, across a change of others; one that changed or left is retired:
// no new Run gets it, and it closes once nothing holds it. A server starts on
// its first use and stops once no Run held it for a while; the next Run starts
// it again. A server that fails to start or to answer fails no Run: the Run
// goes on without its tools, and the Pool keeps the error for the list.
//
// Of files only the person's global one is read, never one in a folder a
// Session works in, so a cloned repository cannot make the Daemon start a
// command. The values of env and headers never appear in an answer or an error
// text.
package mcppool

import (
	"cmp"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/adapters/mcp"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/settingsfile"
	"github.com/jinhuang712/gotato/models"
)

// idleGrace is how long a server no Run holds stays started. A person reads a
// reply and writes the next prompt in this time, and a server started again
// costs its start: a package download for some, seconds for most.
const idleGrace = 10 * time.Minute

// failedConnectBackoff skips re-dialing a broken MCP server briefly between
// Runs unless the user explicitly checks or edits its config.
// [LIVENESS] one hanging MCP server must not stall every consecutive Run by a full connect timeout.
const failedConnectBackoff = 15 * time.Second

// defaultToolCallIdle bounds silence during a single MCP tool execution.
// [LIVENESS] a hung connected MCP tool cannot stall a Run indefinitely.
const defaultToolCallIdle = 5 * time.Minute

// Config says where MCP server definitions live.
type Config struct {
	// Dir is the person's configuration directory, whose contract.MCPFile
	// holds the definitions when Store is nil. Empty names no server and
	// refuses every change.
	Dir string
	// Store keeps the definitions elsewhere, such as in a database.
	Store Store
	// CallIdleTimeout bounds silence during a single MCP tool execution
	// (reset by progress notifications). Zero uses the 5-minute default;
	// negative disables the bound.
	CallIdleTimeout time.Duration
	// grace replaces idleGrace in a test, and connect the adapter's bound of
	// one connect and listing.
	grace, connect time.Duration
}

// Pool is the MCP servers of a Daemon. It is safe for concurrent use.
type Pool struct {
	store Store
	// path is that of the person's file, for the list, and empty over a Store
	// of Config.
	path string
	// grace is how long a server no Run holds stays started, and connect
	// bounds one connect and listing. failBackoff caches connect failures
	// briefly, and callIdle bounds silent MCP tool executions.
	grace, connect, failBackoff, callIdle time.Duration

	// writing keeps one change or read of the definitions at a time.
	//
	// [CONCURRENCY] the servers follow the definitions in the order these were read in; two reads at once could end with the older one.
	writing sync.Mutex

	mu       sync.Mutex
	defs     map[string]contract.MCPServer
	problems []contract.Problem
	// read is set by the first read of the definitions, and untold by each
	// later one that found another configuration, until the Clients are told or
	// TakeChanged.
	read   bool
	untold bool
	// changed tells the Clients of the servers as they are now; nil until
	// OnChange.
	changed func()
	// live are the servers a new Run gets, by name; open are those not
	// closed yet, retired ones included.
	live   map[string]*toolSet
	open   map[*server]struct{}
	closed bool
	// ending are the last closes by the server's name, each closed once that
	// server is gone. closing counts those in flight, and closeErr is what
	// failed in them since Close.
	ending   map[string]<-chan struct{}
	closing  sync.WaitGroup
	closeErr error
}

// New returns a Pool over cfg. It reads nothing until it is asked.
func New(cfg Config) *Pool {
	callIdle := defaultToolCallIdle
	if cfg.CallIdleTimeout < 0 {
		callIdle = 0
	} else if cfg.CallIdleTimeout > 0 {
		callIdle = cfg.CallIdleTimeout
	}
	p := &Pool{
		store: cfg.Store,
		grace: cmp.Or(cfg.grace, idleGrace), connect: cmp.Or(cfg.connect, mcp.DefaultConnectTimeout),
		failBackoff: failedConnectBackoff, callIdle: callIdle,
		defs: map[string]contract.MCPServer{}, live: map[string]*toolSet{},
		open: map[*server]struct{}{}, ending: map[string]<-chan struct{}{},
	}
	if p.store == nil {
		file := settingsfile.In(cfg.Dir, contract.MCPFile)
		p.store, p.path = fileStore{file: file}, file.Path()
	}
	return p
}

// OnChange has changed called whenever a server connects, fails, stops while
// idle or lists other tools, if List then shows it otherwise than before.
// A read alone, such as List, never calls it. It is called with no lock held,
// so it may use the Pool. Several servers may call it at once, and whoever
// uses the server waits for it, so it must be safe for concurrent use and not
// block. It replaces the function given before.
func (p *Pool) OnChange(changed func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.changed = changed
}

// Pin compares the definitions and returns the ToolSets of a Run being
// admitted, sorted by name. A server whose definition changed or left is
// retired. It holds the others, so none stops or closes under the Run until
// release, which may be called more than once. Release it once the Run settles.
func (p *Pool) Pin() (sets []models.ToolSet, release func()) {
	_ = p.sync(nil, func(error) {
		live := p.sorted()
		sets, release = toolSetsOf(live), p.hold(live)
	})
	return sets, release
}

// sorted is the servers a new Run gets, sorted by name. The caller holds
// mu.
func (p *Pool) sorted() []*toolSet {
	live := make([]*toolSet, 0, len(p.live))
	for _, name := range slices.Sorted(maps.Keys(p.live)) {
		live = append(live, p.live[name])
	}
	return live
}

func toolSetsOf(live []*toolSet) []models.ToolSet {
	sets := make([]models.ToolSet, len(live))
	for i, s := range live {
		sets[i] = s
	}
	return sets
}

// hold keeps the servers of held from stopping and closing until the release
// it returns, which may be called more than once. The caller holds mu.
func (p *Pool) hold(held []*toolSet) (release func()) {
	for _, s := range held {
		s.holders++
		s.stopIdle()
	}
	return sync.OnceFunc(func() { p.release(held) })
}

// release ends a hold, and closes the retired servers nothing holds then.
func (p *Pool) release(held []*toolSet) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range held {
		s.holders--
		s.settle()
	}
}

// Close closes every server, retired ones included, and waits until each is
// gone. The Pool gives no tools afterwards.
func (p *Pool) Close() error {
	p.mu.Lock()
	p.closed = true
	for s := range p.open {
		s.stopIdle()
		s.stop()
	}
	p.open = map[*server]struct{}{}
	p.live = map[string]*toolSet{}
	p.mu.Unlock()
	p.closing.Wait()
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closeErr
}
