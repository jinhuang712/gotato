package mcppool

import (
	"fmt"
	"log"
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/harness/contract"
)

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
