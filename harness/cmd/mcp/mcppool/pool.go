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
	"cmp"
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
	// grace replaces idleGrace in a test.
	grace time.Duration
}

// Pool is the MCP servers of a Daemon. It is safe for concurrent use.
type Pool struct {
	path  string
	store Store
	// grace is idleGrace; a test shortens it. connect bounds one connect and
	// listing; zero is the adapter's default.
	grace   time.Duration
	connect time.Duration

	// writing keeps one change or read of the definitions at a time.
	//
	// [CONCURRENCY] each writer reads the file, changes it and writes it whole; two at once would lose one change.
	writing sync.Mutex

	mu       sync.Mutex
	defs     map[string]contract.MCPServer
	problems []string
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
}

// New returns a Pool over cfg. It reads nothing until it is asked.
func New(cfg Config) *Pool {
	p := &Pool{
		store: cfg.Store,
		grace: cmp.Or(cfg.grace, idleGrace),
		defs:  map[string]contract.MCPServer{}, live: map[string]*toolSet{},
		open: map[*server]struct{}{},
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
	return readStore(p.store)
}

// readStore loads and validates server definitions from store, matching readFile.
func readStore(store Store) parsed {
	defs, problems, err := store.Load()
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

// Pin compares the file and returns the ToolSets of a Run being admitted, sorted
// by name. A server whose definition changed or left is retired. It holds the
// others, so none stops or closes under the Run until release, which may be
// called more than once. Release it once the Run settles.
func (p *Pool) Pin() (sets []models.ToolSet, release func()) {
	_ = p.sync(nil, func(error) {
		live := p.liveLocked()
		sets, release = toolSetsOf(live), p.hold(live)
	})
	return sets, release
}

// sync brings the servers in line with the definitions as they are kept now,
// and lets read look at the result. When write is given, it first changes what
// is kept; its error is returned, and nothing else is done then. read is given
// the error of reading the definitions, which leaves the servers as they were.
//
// [CONCURRENCY] a change, an admission and a check each act on one read of the definitions, under one lock; a second read could answer with another change.
func (p *Pool) sync(write func() error, read func(loadErr error)) error {
	closing, err := p.syncLocked(write, read)
	closeAll(closing)
	return err
}

// syncLocked is sync without closing the ToolSets it returns, which nothing
// holds any more: a close can take seconds and is done outside the locks.
func (p *Pool) syncLocked(write func() error, read func(loadErr error)) ([]*mcp.ToolSet, error) {
	p.writing.Lock()
	defer p.writing.Unlock()
	if write != nil {
		if err := write(); err != nil {
			return nil, err
		}
	}
	file := p.load()
	p.mu.Lock()
	defer p.mu.Unlock()
	closing := p.reconcileLocked(file)
	read(file.err)
	return closing, nil
}

// reconcileLocked takes in the file as read, retires what changed, makes what
// is new, and returns the ToolSets to close outside the lock. The caller holds
// mu.
func (p *Pool) reconcileLocked(file parsed) []*mcp.ToolSet {
	if p.read && p.differsLocked(file) {
		p.untold = true
	}
	p.read, p.problems = true, file.problems
	if file.err != nil {
		// [FAILURE-CLASS] a failed Store read keeps the last known live pool intact.
		return nil
	}
	p.defs = file.servers
	closing := p.retireChanged(file.servers)
	p.startNew(file.servers)
	return closing
}

// differsLocked reports whether the file as read says another configuration
// than the last read did. The caller holds mu.
func (p *Pool) differsLocked(file parsed) bool {
	if !slices.Equal(p.problems, file.problems) {
		return true
	}
	return file.err == nil && !maps.EqualFunc(p.defs, file.servers, func(a, b contract.MCPServer) bool {
		return same(a, b) && slices.Equal(a.DisabledTools, b.DisabledTools)
	})
}

// TakeChanged reports whether a read since the last call found another
// configuration than the read before it, such as after an edit of the file, and
// forgets it. Whoever asks tells the Clients. A call of OnChange's function
// forgets it too, since the Clients then read the whole list. The first read is
// no change, and a closed Pool reports none.
func (p *Pool) TakeChanged() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	changed := p.untold && !p.closed
	p.untold = false
	return changed
}

// liveLocked is the servers a new Run gets, sorted by name. The caller holds
// mu.
func (p *Pool) liveLocked() []*toolSet {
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

// closeAll closes each ToolSet of sets that is there.
func closeAll(sets []*mcp.ToolSet) {
	for _, set := range sets {
		closeSet(set)
	}
}

// retireChanged retires each live server whose definition changed, left the
// file or was turned off, and returns the ToolSets of those nothing holds, to
// close outside the lock. The caller holds mu.
func (p *Pool) retireChanged(defs map[string]contract.MCPServer) (closing []*mcp.ToolSet) {
	for name, s := range p.live {
		if def, ok := defs[name]; ok && same(def, s.def) {
			// [CONTRACT] a Run keeps the tool selection it pinned, even when it lists tools again.
			if !slices.Equal(s.disabled, def.DisabledTools) {
				p.live[name] = &toolSet{server: s.server, disabled: slices.Clone(def.DisabledTools)}
			}
			continue
		}
		s.retired = true
		delete(p.live, name)
		closing = append(closing, s.settle())
	}
	return closing
}

// startNew makes the server of each definition that is on and has none, not
// started yet. The caller holds mu.
func (p *Pool) startNew(defs map[string]contract.MCPServer) {
	if p.closed {
		return
	}
	for name, def := range defs {
		if def.Disabled || p.live[name] != nil {
			continue
		}
		s := p.newServer(cloneServer(def))
		p.live[name] = &toolSet{server: s, disabled: slices.Clone(def.DisabledTools)}
		p.open[s] = struct{}{}
	}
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
	var closing []*mcp.ToolSet
	p.mu.Lock()
	for _, s := range held {
		s.holders--
		closing = append(closing, s.settle())
	}
	p.mu.Unlock()
	closeAll(closing)
}

// List compares the file and lists its servers by name, with how each stands,
// the file's problems and its path.
func (p *Pool) List() contract.MCPServerList {
	list := contract.MCPServerList{Servers: []contract.MCPServerInfo{}, Path: p.path}
	_ = p.sync(nil, func(error) {
		list.Problems = slices.Clone(p.problems)
		for _, name := range slices.Sorted(maps.Keys(p.defs)) {
			list.Servers = append(list.Servers, p.info(p.defs[name], p.live[name]))
		}
	})
	return list
}

// change runs write, which changes the definition of a server where it is
// kept, and answers how the server stands then.
func (p *Pool) change(name string, write func() error) (info contract.MCPServerInfo, err error) {
	writeErr := p.sync(write, func(loadErr error) {
		var def contract.MCPServer
		if def, err = p.defOf(name, loadErr); err == nil {
			info = p.info(def, p.live[name])
		}
	})
	return info, cmp.Or(writeErr, err)
}

// defOf is the definition of a server as sync read it, or why there is none.
// The caller holds mu.
func (p *Pool) defOf(name string, loadErr error) (contract.MCPServer, error) {
	if loadErr != nil {
		return contract.MCPServer{}, fmt.Errorf("mcp: reload server %q: %w", name, loadErr)
	}
	def, ok := p.defs[name]
	if !ok {
		return contract.MCPServer{}, fail(ErrNotFound, "no server %q in %s", name, contract.MCPFile)
	}
	return def, nil
}

// info is how the server s of a definition stands; s is nil for one that is
// off. The caller holds mu.
func (p *Pool) info(def contract.MCPServer, s *toolSet) contract.MCPServerInfo {
	out := contract.MCPServerInfo{
		Name: def.Name, Kind: kindOf(def), Command: def.Command, Args: slices.Clone(def.Args), URL: def.URL,
		EnvNames: slices.Sorted(maps.Keys(def.Env)), HeaderNames: slices.Sorted(maps.Keys(def.Headers)),
		Disabled: def.Disabled, State: contract.MCPStateOff,
	}
	if s != nil {
		out.State, out.Error, out.Tools = s.state, s.errText, slices.Clone(s.known)
	}
	for i := range out.Tools {
		out.Tools[i].Disabled = slices.Contains(def.DisabledTools, out.Tools[i].Name)
		if !out.Tools[i].Disabled {
			out.Tokens += out.Tools[i].Tokens
		}
	}
	return out
}

// Check compares the file, connects the server and lists its tools now,
// bounded by the connect timeout, and answers how it stands. A server that is
// turned off starts nothing. A server no Run holds stops after the grace
// period.
func (p *Pool) Check(ctx context.Context, name string) (contract.MCPServerInfo, error) {
	var (
		def     contract.MCPServer
		checked *toolSet
		release func()
		err     error
	)
	_ = p.sync(nil, func(loadErr error) {
		if def, err = p.defOf(name, loadErr); err != nil {
			return
		}
		if checked = p.live[name]; checked != nil {
			release = p.hold([]*toolSet{checked})
		}
	})
	if err != nil {
		return contract.MCPServerInfo{}, err
	}
	if checked != nil {
		defer release()
		// [FAILURE-CLASS] a server that fails is answered as failed, with its error, not as a failed request.
		_, _ = checked.Tools(ctx)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.info(def, checked), nil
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
