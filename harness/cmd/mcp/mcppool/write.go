package mcppool

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/settingsfile"
)

// fileEntry is one server as the writers put it in the file: the form the
// servers' READMEs show.
type fileEntry struct {
	Command  string            `json:"command,omitempty"`
	Args     []string          `json:"args,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	URL      string            `json:"url,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
	Disabled bool              `json:"disabled,omitempty"`
	// DisabledTools is the key keyDisabledTools.
	DisabledTools []string `json:"disabledTools,omitempty"`
}

// Put adds a server, or replaces the entry of that name whole,
// and answers how it stands. Every other entry and key stays as it was.
func (p *Pool) Put(s contract.MCPServer) (contract.MCPServerInfo, error) {
	s.Command, s.URL = strings.TrimSpace(s.Command), strings.TrimSpace(s.URL)
	if err := errors.Join(checkName(s.Name), checkServer(s)); err != nil {
		return contract.MCPServerInfo{}, fail(ErrInvalid, "the server %q: %v", s.Name, err)
	}
	if p.store != nil {
		return p.change(s.Name, func() error { return p.store.Put(cloneServer(s)) })
	}
	return p.change(s.Name, p.edit(func(file *settingsfile.Document) error {
		return file.Set(fileEntry{Command: s.Command, Args: s.Args, Env: s.Env, URL: s.URL, Headers: s.Headers, Disabled: s.Disabled, DisabledTools: s.DisabledTools}, keyServers, s.Name)
	}))
}

// Change changes the parts of a server that c gives, and keeps every other key
// of its entry as it was.
func (p *Pool) Change(name string, c contract.ChangeMCPServer) (contract.MCPServerInfo, error) {
	if p.store != nil {
		cloned := contract.ChangeMCPServer{Tools: maps.Clone(c.Tools)}
		if c.Disabled != nil {
			v := *c.Disabled
			cloned.Disabled = &v
		}
		return p.change(name, func() error { return p.store.Change(name, cloned) })
	}
	return p.change(name, p.edit(func(file *settingsfile.Document) error { return changeEntry(file, name, c) }))
}

// changeEntry changes the entry of a server in the file: turned off, or on
// again, and each tool c names turned off or on.
func changeEntry(file *settingsfile.Document, name string, c contract.ChangeMCPServer) error {
	raw := file.Get(keyServers, name)
	if raw == nil {
		return fail(ErrNotFound, "no server %q in %s", name, contract.MCPFile)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil || keys == nil {
		return fail(ErrInvalid, "the server %q of %s is not an object; fix it first", name, contract.MCPFile)
	}
	if c.Disabled != nil {
		file.Delete(keyServers, name, keyDisabled)
		if *c.Disabled {
			if err := file.Set(true, keyServers, name, keyDisabled); err != nil {
				return err
			}
		}
	}
	return turnTools(file, name, keys[keyDisabledTools], c.Tools)
}

// turnTools turns each tool of turn off, with false, or on, in the entry of a
// server whose list of the tools that are off is raw. The list leaves the
// entry when it is empty.
func turnTools(file *settingsfile.Document, name string, raw json.RawMessage, turn map[string]bool) error {
	if len(turn) == 0 {
		return nil
	}
	off, err := toolsOff(raw, turn)
	if err != nil {
		return fail(ErrInvalid, "the server %q of %s: %v; fix it first", name, contract.MCPFile, err)
	}
	if len(off) == 0 {
		file.Delete(keyServers, name, keyDisabledTools)
		return nil
	}
	return file.Set(off, keyServers, name, keyDisabledTools)
}

// toolsOff is the list raw of the tools that are off, once each tool of turn
// is turned off, with false, or on: each once, sorted.
func toolsOff(raw json.RawMessage, turn map[string]bool) ([]string, error) {
	var off []string
	if raw != nil {
		if err := json.Unmarshal(raw, &off); err != nil {
			return nil, fmt.Errorf("%s is not a list of names", keyDisabledTools)
		}
	}
	for tool, on := range turn {
		off = slices.DeleteFunc(off, func(name string) bool { return name == tool })
		if !on {
			off = append(off, tool)
		}
	}
	slices.Sort(off)
	return off, nil
}

// Remove takes a server out. It closes once no Run holds it.
func (p *Pool) Remove(name string) error {
	remove := func() error { return p.store.Remove(name) }
	if p.store == nil {
		remove = p.edit(func(file *settingsfile.Document) error {
			if file.Get(keyServers, name) == nil {
				return fail(ErrNotFound, "no server %q in %s", name, contract.MCPFile)
			}
			file.Delete(keyServers, name)
			return nil
		})
	}
	return p.sync(remove, func(error) {})
}

// edit is the write of a sync that lets change change the file, whose servers
// key is an object, or not there. What it does not change stays as the person
// wrote it.
func (p *Pool) edit(change func(file *settingsfile.Document) error) (write func() error) {
	return func() error {
		if p.path == "" {
			return ErrNoDir
		}
		return settingsfile.In(filepath.Dir(p.path), contract.MCPFile).Edit(func(text []byte) ([]byte, error) {
			// [DATA-LOSS] a file that does not parse is never written over, so the person's text is kept.
			file, err := settingsfile.Parse(text)
			if err != nil {
				return nil, fail(ErrInvalid, "%s does not parse; fix it first: %v", p.path, err)
			}
			var servers map[string]json.RawMessage
			// [DATA-LOSS] a servers key that is not an object is the person's text, never written over.
			if raw := file.Get(keyServers); raw != nil && json.Unmarshal(raw, &servers) != nil {
				return nil, fail(ErrInvalid, "%s of %s is not an object; fix it first", keyServers, p.path)
			}
			err = change(file)
			return file.Text(), err
		})
	}
}
