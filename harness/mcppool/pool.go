// Package mcppool keeps the MCP servers the person names in contract.MCPFile,
// one ToolSet each, shared by every Session of the Daemon. A Session never
// owns one.
//
// The file is compared when a Run is admitted (Pin), with no watcher and no
// reload command. A Run holds the servers from its admission to its end, so a
// server it may use is neither stopped nor closed under it.
// A definition that did not change keeps its ToolSet, and its connection or
// process, across a change of the file; one that changed or left is retired:
// no new Run gets it, and it closes once nothing holds it. A server starts on
// its first use and stops once no Run held it for a while; the next Run starts
// it again. A server that fails to start or to answer fails no Run: the Run
// goes on without its tools, and the Pool keeps the error for the list.
//
// Only the person's global file is read, never one in a folder a Session works
// in, so a cloned repository cannot make the Daemon start a command. The
// values of env and headers never appear in an answer or an error text.
package mcppool

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/adapters/mcp"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// idleGrace is how long a server no Run holds stays started. A person reads a
// reply and writes the next prompt in this time, and a server started again
// costs its start: a package download for some, seconds for most.
const idleGrace = 10 * time.Minute

// Store loads and persists MCP server definitions for a Pool. When
// Config.Store is nil, Pool reads and writes contract.MCPFile under
// Config.Dir. Pool deep-copies definitions read from and passed to Store so
// concurrent updates cannot mutate pinned Runs.
type Store interface {
	// Load returns a snapshot of all configured MCP server definitions by name
	// and any non-fatal problems encountered while reading them. Returning a
	// non-nil error keeps the Pool's current live servers intact.
	Load() (servers map[string]contract.MCPServer, problems []string, err error)
	// Put creates or replaces a server definition.
	Put(s contract.MCPServer) error
	// Change updates Disabled and/or DisabledTools on an existing server.
	Change(name string, c contract.ChangeMCPServer) error
	// Remove deletes a server definition by name.
	Remove(name string) error
}

// Config says where MCP server definitions live.
type Config struct {
	// Dir is the person's configuration directory, which holds
	// contract.MCPFile, when Store is nil. Empty names no server and refuses
	// every change.
	Dir string
	// Store loads and persists MCP server definitions (for example in a
	// database). When set, Pool uses Store instead of contract.MCPFile.
	Store Store
}

// Pool is the MCP servers of a Daemon. It is safe for concurrent use.
type Pool struct {
	path  string
	store Store
	// grace is idleGrace; a test shortens it. connect bounds one connect and
	// listing; zero is the adapter's default.
	grace   time.Duration
	connect time.Duration

	// writing keeps one change of the file at a time.
	//
	// [CONCURRENCY] each writer reads the file, changes it and writes it whole; two at once would lose one change.
	writing sync.Mutex

	mu sync.Mutex
	// version changes whenever the ToolSets a new Run gets do.
	version  uint64
	defs     map[string]contract.MCPServer
	problems []string
	// live are the servers a new Run gets, by name; open are those not
	// closed yet, retired ones included; leases are the holds of the Runs in
	// flight.
	live   map[string]*toolSet
	open   map[*server]struct{}
	leases map[*lease]struct{}
	closed bool
}

// lease is one Run's hold on the servers.
type lease struct {
	servers []*server
	once    sync.Once
}

// New returns a Pool over cfg. It reads nothing until it is asked.
func New(cfg Config) *Pool {
	p := &Pool{
		store: cfg.Store,
		grace: idleGrace,
		defs:  map[string]contract.MCPServer{}, live: map[string]*toolSet{},
		open: map[*server]struct{}{}, leases: map[*lease]struct{}{},
	}
	if cfg.Store == nil && cfg.Dir != "" {
		dir, err := filepath.Abs(cfg.Dir)
		if err != nil {
			dir = cfg.Dir
		}
		p.path = filepath.Join(dir, contract.MCPFile)
	}
	return p
}

// connectTimeout bounds one connect and listing.
func (p *Pool) connectTimeout() time.Duration {
	if p.connect > 0 {
		return p.connect
	}
	return mcp.DefaultConnectTimeout
}

// load reads the current MCP server definitions from Store or mcp.json.
func (p *Pool) load() parsed {
	if p.store == nil {
		return readFile(p.path)
	}
	defs, problems, err := p.store.Load()
	out := parsed{servers: map[string]contract.MCPServer{}, problems: slices.Clone(problems)}
	if err != nil {
		// [SECURITY] keep raw store/DSN errors in the log, out of public Problems.
		log.Printf("mcppool: load mcp store: %v", err)
		out.err = err
		out.problems = append(out.problems, "mcp store is unavailable")
		return out
	}
	for _, name := range slices.Sorted(maps.Keys(defs)) {
		s := cloneServer(defs[name])
		s.Name = name
		s.Command, s.URL = strings.TrimSpace(s.Command), strings.TrimSpace(s.URL)
		prefix := "mcp server " + name
		if err := errors.Join(checkName(name), checkServer(s)); err != nil {
			out.problems = append(out.problems, prefix+": "+err.Error())
			continue
		}
		out.problems = append(out.problems, credentialWarnings(prefix, s)...)
		out.servers[name] = s
	}
	return out
}

// Current compares the file and returns the ToolSets a new Run gets, sorted
// by name, and a version that changes whenever they do. A server whose
// definition changed or left is retired. It holds nothing: a Run is admitted
// with Pin.
func (p *Pool) Current() ([]models.ToolSet, uint64) {
	sets, version, _ := p.sync()
	return sets, version
}

func (p *Pool) sync() ([]models.ToolSet, uint64, error) {
	p.writing.Lock()
	file := p.load()
	p.mu.Lock()
	sets, version, closing := p.reconcileLocked(file)
	p.mu.Unlock()
	p.writing.Unlock()
	closeAll(closing)
	return sets, version, file.err
}

// Pin is Current for a Run being admitted: it also holds the ToolSets it
// returns, and every server made after it, so none stops or closes under the
// Run until release, which may be called more than once. Release it once the
// Run settles.
func (p *Pool) Pin() (sets []models.ToolSet, version uint64, release func()) {
	p.writing.Lock()
	file := p.load()
	p.mu.Lock()
	sets, version, closing := p.reconcileLocked(file)
	l := p.hold()
	p.mu.Unlock()
	p.writing.Unlock()
	closeAll(closing)
	return sets, version, func() { l.once.Do(func() { p.release(l) }) }
}

// reconcileLocked takes in the file as read, retires what changed, makes what
// is new, and returns the ToolSets a new Run gets, their version, and the
// ToolSets to close outside the lock. The caller holds mu.
func (p *Pool) reconcileLocked(file parsed) ([]models.ToolSet, uint64, []*mcp.ToolSet) {
	if file.err != nil {
		// [FAILURE-CLASS] a failed Store read keeps the last known live pool intact.
		p.problems = file.problems
		return p.liveSetsLocked(), p.version, nil
	}
	p.defs, p.problems = file.servers, file.problems
	closing, changed := p.retireChanged(file.servers)
	added := p.startNew(file.servers)
	if changed || added {
		p.version++
	}
	return p.liveSetsLocked(), p.version, closing
}

func (p *Pool) liveSetsLocked() []models.ToolSet {
	sets := make([]models.ToolSet, 0, len(p.live))
	for _, name := range slices.Sorted(maps.Keys(p.live)) {
		sets = append(sets, p.live[name])
	}
	return sets
}

// closeAll closes each ToolSet of sets that is there.
func closeAll(sets []*mcp.ToolSet) {
	for _, set := range sets {
		closeSet(set)
	}
}

// retireChanged retires each live server whose definition changed, left the
// file or was turned off, and returns the ToolSets of those nothing holds, to
// close outside the lock. The caller holds mu.
func (p *Pool) retireChanged(defs map[string]contract.MCPServer) (closing []*mcp.ToolSet, changed bool) {
	for name, s := range p.live {
		if def, ok := defs[name]; ok && same(def, s.def) {
			// [CONTRACT] a Run keeps the tool selection it pinned, even when it lists tools again.
			if !slices.Equal(s.disabled, def.DisabledTools) {
				p.live[name] = &toolSet{server: s.server, disabled: slices.Clone(def.DisabledTools)}
				changed = true
			}
			continue
		}
		s.retired, changed = true, true
		delete(p.live, name)
		closing = append(closing, s.settle())
	}
	return closing, changed
}

// startNew makes the server of each definition that is on and has none, not
// started yet, and reports whether it made any. The caller holds mu.
func (p *Pool) startNew(defs map[string]contract.MCPServer) (added bool) {
	if p.closed {
		return false
	}
	for name, def := range defs {
		if def.Disabled || p.live[name] != nil {
			continue
		}
		s := p.newServer(cloneServer(def))
		p.live[name] = &toolSet{server: s, disabled: slices.Clone(def.DisabledTools)}
		p.open[s], added = struct{}{}, true
		// [LIVENESS] a Run in flight builds its Session from its Agent as that Agent is registered when the Run starts, which an admission after this change may have done with the new server, so every open hold takes it too.
		for l := range p.leases {
			l.servers = append(l.servers, s)
			s.holders++
		}
	}
	return added
}

// hold takes a lease on every live server. The caller holds mu.
func (p *Pool) hold() *lease {
	l := &lease{}
	for _, s := range p.live {
		s.holders++
		s.stopIdle()
		l.servers = append(l.servers, s.server)
	}
	p.leases[l] = struct{}{}
	return l
}

// release ends a hold, and closes the retired servers nothing holds then.
func (p *Pool) release(l *lease) {
	var closing []*mcp.ToolSet
	p.mu.Lock()
	delete(p.leases, l)
	for _, s := range l.servers {
		s.holders--
		closing = append(closing, s.settle())
	}
	p.mu.Unlock()
	closeAll(closing)
}

// List compares the file and lists its servers by name, with how each stands,
// the file's problems and its path.
func (p *Pool) List() contract.MCPServerList {
	p.Current()
	p.mu.Lock()
	defer p.mu.Unlock()
	list := contract.MCPServerList{Servers: []contract.MCPServerInfo{}, Problems: slices.Clone(p.problems), Path: p.path}
	for _, name := range slices.Sorted(maps.Keys(p.defs)) {
		list.Servers = append(list.Servers, p.info(p.defs[name]))
	}
	return list
}

// infoOf compares the file and answers how one server stands.
func (p *Pool) infoOf(name string) (contract.MCPServerInfo, error) {
	if _, _, err := p.sync(); err != nil {
		return contract.MCPServerInfo{}, fmt.Errorf("mcp: reload server %q: %w", name, err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	def, ok := p.defs[name]
	if !ok {
		return contract.MCPServerInfo{}, fail(ErrNotFound, "no server %q in %s", name, contract.MCPFile)
	}
	return p.info(def), nil
}

// info is how a server stands. The caller holds mu.
func (p *Pool) info(def contract.MCPServer) contract.MCPServerInfo {
	out := contract.MCPServerInfo{
		Name: def.Name, Kind: kindOf(def), Command: def.Command, Args: slices.Clone(def.Args), URL: def.URL,
		EnvNames: slices.Sorted(maps.Keys(def.Env)), HeaderNames: slices.Sorted(maps.Keys(def.Headers)),
		Disabled: def.Disabled, State: contract.MCPStateOff,
	}
	if s := p.live[def.Name]; s != nil {
		out.State, out.Error, out.Tools = s.state, s.errText, slices.Clone(s.known)
	}
	var on []string
	for i := range out.Tools {
		out.Tools[i].Disabled = slices.Contains(def.DisabledTools, out.Tools[i].Name)
		if !out.Tools[i].Disabled {
			on = append(on, def.Name+"."+out.Tools[i].Name)
		}
	}
	if s := p.live[def.Name]; s != nil && !def.Disabled {
		out.Tokens = listedTokens(def.Name, s.description, on)
	}
	return out
}

// Check compares the file, connects the server and lists its tools now,
// bounded by the connect timeout, and answers how it stands. A server that is
// turned off starts nothing. A server no Run holds stops after the grace
// period.
func (p *Pool) Check(ctx context.Context, name string) (contract.MCPServerInfo, error) {
	p.Current()
	p.mu.Lock()
	s := p.live[name]
	p.mu.Unlock()
	if s != nil {
		// [FAILURE-CLASS] a server that fails is answered as failed, with its error, not as a failed request.
		_, _ = s.Tools(ctx)
	}
	return p.infoOf(name)
}

// Close closes every server, retired ones included. The Pool gives no tools
// afterwards.
func (p *Pool) Close() error {
	p.mu.Lock()
	p.closed = true
	var sets []*mcp.ToolSet
	for s := range p.open {
		s.stopIdle()
		if s.set != nil {
			sets = append(sets, s.set)
		}
		s.set, s.tools = nil, nil
	}
	p.open = map[*server]struct{}{}
	p.live = map[string]*toolSet{}
	p.mu.Unlock()
	var errs []error
	for _, set := range sets {
		errs = append(errs, set.Close())
	}
	return errors.Join(errs...)
}
