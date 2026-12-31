package mcppool

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/refusal"
)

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
		if def, err = defOf(p.defs, name, loadErr); err == nil {
			info = infoOf(def, p.live[name])
		}
	})
	return info, cmp.Or(writeErr, err)
}

// defOf is the definition of a server among defs, or why there is none. loadErr
// is why defs could not be read.
func defOf(defs map[string]contract.MCPServer, name string, loadErr error) (contract.MCPServer, error) {
	if loadErr != nil {
		return contract.MCPServer{}, fmt.Errorf("mcp: reload server %q: %w", name, loadErr)
	}
	def, ok := defs[name]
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
		out.Key = keyOf(def, s.state == contract.MCPStateFailed && s.refused.Load())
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
// stands. The Store is given the Secrets that a Key stands for.
func (p *Pool) Change(name string, c contract.ChangeMCPServer) (contract.MCPServerInfo, error) {
	return p.changeOf(name, func() (err error) {
		c.Secrets = nil
		if c.Key != nil {
			if c.Secrets, err = p.secrets(name, *c.Key); err != nil {
				return err
			}
			c.Key = nil
		}
		return p.store.Change(name, c)
	})
}

// secrets is the change that gives a server its key, by its definition as it is
// kept now. The caller holds writing.
func (p *Pool) secrets(name, key string) (map[string]string, error) {
	kept := p.load()
	def, err := defOf(kept.servers, name, kept.err)
	if err != nil {
		return nil, err
	}
	secrets, err := secretsOf(def, key)
	if err != nil {
		return nil, refusal.Of(ErrInvalid, "the key of the server %q: %v", name, err)
	}
	return secrets, nil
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
		if def, err = defOf(p.defs, name, loadErr); err != nil {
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
		p.mu.Lock()
		live.retryAfter = time.Time{}
		p.mu.Unlock()
		// [FAILURE-CLASS] a server that fails is answered as failed, with its error, not as a failed request.
		_, _ = live.Tools(ctx)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return infoOf(def, live), nil
}
