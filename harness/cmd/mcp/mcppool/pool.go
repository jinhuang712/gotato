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
	"context"
	"fmt"
	"log"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/adapters/mcp"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/refusal"
	"github.com/jinhuang712/gotato/harness/internal/settingsfile"
	"github.com/jinhuang712/gotato/models"
)

// idleGrace is how long a server no Run holds stays started. A person reads a
// reply and writes the next prompt in this time, and a server started again
// costs its start: a package download for some, seconds for most.
const idleGrace = 10 * time.Minute

// Config says where MCP server definitions live.
type Config struct {
	// Dir is the person's configuration directory, whose contract.MCPFile
	// holds the definitions when Store is nil. Empty names no server and
	// refuses every change.
	Dir string
	// Store keeps the definitions elsewhere, such as in a database.
	Store Store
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
	// bounds one connect and listing.
	grace, connect time.Duration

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
	p := &Pool{
		store: cfg.Store,
		grace: cmp.Or(cfg.grace, idleGrace), connect: cmp.Or(cfg.connect, mcp.DefaultConnectTimeout),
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

// definitions are the servers a Store keeps, by name, and the problems of
// them. err is why nothing can be said of the servers, which then stay as they
// were.
type definitions struct {
	servers  map[string]contract.MCPServer
	problems []contract.Problem
	err      error
}

// load reads the definitions, and leaves out those that cannot be a server.
func (p *Pool) load() definitions {
	kept, problems, err := p.store.Load()
	out := definitions{servers: map[string]contract.MCPServer{}, problems: slices.Clone(problems), err: err}
	if err != nil && len(problems) == 0 {
		// [SECURITY] the error of a database can hold its address and its password; it goes to the log and not to the person.
		log.Printf("mcppool: load mcp store: %v", err)
		out.problems = []contract.Problem{{Why: "mcp store is unavailable"}}
	}
	for _, name := range slices.Sorted(maps.Keys(kept)) {
		label := fmt.Sprintf("the MCP server %q", name)
		s := kept[name]
		s.Name = name
		s, err := checked(s)
		if err != nil {
			out.problems = append(out.problems, contract.Problem{Path: p.path, Why: label + ": " + err.Error()})
			continue
		}
		for _, warning := range credentialWarnings(label, s) {
			out.problems = append(out.problems, contract.Problem{Path: p.path, Why: warning})
		}
		out.servers[name] = s
	}
	return out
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

// sync brings the servers in line with the definitions as they are kept now,
// and lets read look at the result. When write is given, it first changes what
// is kept; its error is returned, and nothing else is done then. read is given
// the error of reading the definitions, which leaves the servers as they were.
//
// [CONCURRENCY] a change, an admission and a check each act on one read of the definitions, under one lock; a second read could answer with another change.
func (p *Pool) sync(write func() error, read func(loadErr error)) error {
	p.writing.Lock()
	defer p.writing.Unlock()
	if write != nil {
		if err := write(); err != nil {
			return err
		}
	}
	kept := p.load()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reconcile(kept)
	read(kept.err)
	return nil
}

// reconcile takes in the definitions as read, retires what changed and makes what is
// new. The caller holds mu.
func (p *Pool) reconcile(kept definitions) {
	if p.read && p.differs(kept) {
		p.untold = true
	}
	p.read, p.problems = true, kept.problems
	if kept.err != nil {
		// [FAILURE-CLASS] a read that failed, or a file in the middle of an edit, says nothing of the servers, so they stay.
		return
	}
	p.defs = kept.servers
	p.retireChanged(kept.servers)
	p.startNew(kept.servers)
}

// differs reports whether the definitions as read say another configuration
// than the last read did. The caller holds mu.
func (p *Pool) differs(kept definitions) bool {
	if !slices.Equal(p.problems, kept.problems) {
		return true
	}
	return kept.err == nil && !maps.EqualFunc(p.defs, kept.servers, func(a, b contract.MCPServer) bool {
		return same(a, b) && slices.Equal(a.DisabledTools, b.DisabledTools)
	})
}

// TakeChanged reports whether a read since the last call found another
// configuration than the read before it, such as after an edit, and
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

// retireChanged retires each live server whose definition changed, left or
// was turned off. The caller holds mu.
func (p *Pool) retireChanged(defs map[string]contract.MCPServer) {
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
		s.settle()
	}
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
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range held {
		s.holders--
		s.settle()
	}
}

// List compares the definitions and lists the servers by name, with how each
// stands, the problems, and the path of the person's file.
func (p *Pool) List() contract.MCPServerList {
	list := contract.MCPServerList{Servers: []contract.MCPServerInfo{}, Path: p.path}
	_ = p.sync(nil, func(error) {
		list.Problems = slices.Clone(p.problems)
		for _, name := range slices.Sorted(maps.Keys(p.defs)) {
			list.Servers = append(list.Servers, infoOf(p.defs[name], p.live[name]))
		}
	})
	return list
}

// changeOf runs write, which changes the definition of a server where it is
// kept, and answers how the server stands then.
func (p *Pool) changeOf(name string, write func() error) (info contract.MCPServerInfo, err error) {
	writeErr := p.sync(write, func(loadErr error) {
		var def contract.MCPServer
		if def, err = p.defOf(name, loadErr); err == nil {
			info = infoOf(def, p.live[name])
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
		return contract.MCPServer{}, refusal.Of(ErrNotFound, "no server %q", name)
	}
	return def, nil
}

// infoOf is how the server s of a definition stands; s is nil for one that is
// off. The caller holds mu.
func infoOf(def contract.MCPServer, s *toolSet) contract.MCPServerInfo {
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

// Put adds a server, or replaces the definition of its name whole, and answers
// how it stands.
func (p *Pool) Put(s contract.MCPServer) (contract.MCPServerInfo, error) {
	s, err := checked(s)
	if err != nil {
		return contract.MCPServerInfo{}, refusal.Of(ErrInvalid, "the server %q: %v", s.Name, err)
	}
	return p.changeOf(s.Name, func() error { return p.store.Put(s) })
}

// Change changes the parts of a server that c gives, and answers how it
// stands.
func (p *Pool) Change(name string, c contract.ChangeMCPServer) (contract.MCPServerInfo, error) {
	return p.changeOf(name, func() error { return p.store.Change(name, c) })
}

// Remove takes a server out. It closes once no Run holds it.
func (p *Pool) Remove(name string) error {
	return p.sync(func() error { return p.store.Remove(name) }, func(error) {})
}

// Check compares the definitions, connects the server and lists its tools now,
// bounded by the connect timeout, and answers how it stands. A server that is
// turned off starts nothing. A server no Run holds stops after the grace
// period.
func (p *Pool) Check(ctx context.Context, name string) (contract.MCPServerInfo, error) {
	var (
		def     contract.MCPServer
		live    *toolSet
		release func()
		err     error
	)
	_ = p.sync(nil, func(loadErr error) {
		if def, err = p.defOf(name, loadErr); err != nil {
			return
		}
		if live = p.live[name]; live != nil {
			release = p.hold([]*toolSet{live})
		}
	})
	if err != nil {
		return contract.MCPServerInfo{}, err
	}
	if live != nil {
		defer release()
		// [FAILURE-CLASS] a server that fails is answered as failed, with its error, not as a failed request.
		_, _ = live.Tools(ctx)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return infoOf(def, live), nil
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
