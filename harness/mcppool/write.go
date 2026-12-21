package mcppool

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The modes of the file and of the directory the writers make: the person's
// only, since the file holds keys in env and headers.
const (
	fileMode = 0o600
	dirMode  = 0o700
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
		p.writing.Lock()
		err := p.store.Put(cloneServer(s))
		p.writing.Unlock()
		if err != nil {
			return contract.MCPServerInfo{}, err
		}
		return p.infoOf(s.Name)
	}
	err := p.edit(func(entries map[string]json.RawMessage) error {
		raw, err := json.Marshal(fileEntry{Command: s.Command, Args: s.Args, Env: s.Env, URL: s.URL, Headers: s.Headers, Disabled: s.Disabled, DisabledTools: s.DisabledTools})
		if err != nil {
			return fmt.Errorf("mcp: encode the server %s: %w", s.Name, err)
		}
		entries[s.Name] = raw
		return nil
	})
	if err != nil {
		return contract.MCPServerInfo{}, err
	}
	return p.infoOf(s.Name)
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
		p.writing.Lock()
		err := p.store.Change(name, cloned)
		p.writing.Unlock()
		if err != nil {
			return contract.MCPServerInfo{}, err
		}
		return p.infoOf(name)
	}
	err := p.edit(func(entries map[string]json.RawMessage) error {
		raw, ok := entries[name]
		if !ok {
			return fail(ErrNotFound, "no server %q in %s", name, contract.MCPFile)
		}
		changed, err := withChange(name, raw, c)
		if err != nil {
			return err
		}
		entries[name] = changed
		return nil
	})
	if err != nil {
		return contract.MCPServerInfo{}, err
	}
	return p.infoOf(name)
}

// withChange is the entry raw of a server with the parts c gives changed:
// turned off, or on again, and each tool c names turned off or on. Every
// other key stays as it was.
func withChange(name string, raw json.RawMessage, c contract.ChangeMCPServer) (json.RawMessage, error) {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil || keys == nil {
		return nil, fail(ErrInvalid, "the server %q of %s is not an object; fix it first", name, contract.MCPFile)
	}
	switch {
	case c.Disabled == nil:
	case *c.Disabled:
		keys[keyDisabled] = json.RawMessage("true")
	default:
		delete(keys, keyDisabled)
	}
	if err := turnTools(keys, c.Tools); err != nil {
		return nil, fail(ErrInvalid, "the server %q of %s: %v; fix it first", name, contract.MCPFile, err)
	}
	changed, err := json.Marshal(keys)
	if err != nil {
		return nil, fmt.Errorf("mcp: encode the server %s: %w", name, err)
	}
	return changed, nil
}

// turnTools turns each tool of turn off, with false, or on, in the keys of an
// entry: the list of the tools that are off holds each once, sorted, and
// leaves the entry when it is empty.
func turnTools(keys map[string]json.RawMessage, turn map[string]bool) error {
	if len(turn) == 0 {
		return nil
	}
	var off []string
	if raw, ok := keys[keyDisabledTools]; ok {
		if err := json.Unmarshal(raw, &off); err != nil {
			return fmt.Errorf("%s is not a list of names", keyDisabledTools)
		}
	}
	for tool, on := range turn {
		off = slices.DeleteFunc(off, func(name string) bool { return name == tool })
		if !on {
			off = append(off, tool)
		}
	}
	if len(off) == 0 {
		delete(keys, keyDisabledTools)
		return nil
	}
	slices.Sort(off)
	raw, err := json.Marshal(off)
	if err != nil {
		return fmt.Errorf("encode %s: %w", keyDisabledTools, err)
	}
	keys[keyDisabledTools] = raw
	return nil
}

// Remove takes a server out. It closes once no Run holds it.
func (p *Pool) Remove(name string) error {
	if p.store != nil {
		p.writing.Lock()
		err := p.store.Remove(name)
		p.writing.Unlock()
		if err != nil {
			return err
		}
		p.Current()
		return nil
	}
	err := p.edit(func(entries map[string]json.RawMessage) error {
		if _, ok := entries[name]; !ok {
			return fail(ErrNotFound, "no server %q in %s", name, contract.MCPFile)
		}
		delete(entries, name)
		return nil
	})
	if err != nil {
		return err
	}
	p.Current()
	return nil
}

// edit reads the file, lets change change its servers, and writes it whole,
// indented. The keys it does not change stay as the person wrote them.
func (p *Pool) edit(change func(entries map[string]json.RawMessage) error) error {
	if p.path == "" {
		return ErrNoDir
	}
	p.writing.Lock()
	defer p.writing.Unlock()
	doc, entries, err := p.readForEdit()
	if err != nil {
		return err
	}
	if err := change(entries); err != nil {
		return err
	}
	encoded, err := json.Marshal(entries)
	if err != nil {
		return fmt.Errorf("mcp: encode %s: %w", p.path, err)
	}
	doc[keyServers] = encoded
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("mcp: encode %s: %w", p.path, err)
	}
	return writeWhole(p.path, append(out, '\n'))
}

// readForEdit reads the file as a writer changes it: its keys, and the
// entries of its servers by name. A missing or empty file is an empty one.
func (p *Pool) readForEdit() (doc, entries map[string]json.RawMessage, err error) {
	doc, entries = map[string]json.RawMessage{}, map[string]json.RawMessage{}
	raw, err := os.ReadFile(p.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return doc, entries, nil
	case err != nil:
		return nil, nil, fmt.Errorf("mcp: read %s: %w", p.path, err)
	case len(bytes.TrimSpace(raw)) == 0:
		return doc, entries, nil
	}
	// [DATA-LOSS] a file that does not parse is never written over, so the person's text is kept.
	if err := json.Unmarshal(raw, &doc); err != nil || doc == nil {
		if err == nil {
			err = errors.New("root value is null")
		}
		return nil, nil, fail(ErrInvalid, "%s does not parse; fix it first: %v", p.path, err)
	}
	if servers, ok := doc[keyServers]; ok {
		// [DATA-LOSS] a servers key that is not an object is the person's text, never written over.
		if err := json.Unmarshal(servers, &entries); err != nil {
			return nil, nil, fail(ErrInvalid, "%s of %s is not an object; fix it first", keyServers, p.path)
		}
	}
	if entries == nil {
		// A servers key of null names none.
		entries = map[string]json.RawMessage{}
	}
	return doc, entries, nil
}

// writeWhole writes data to a temporary file beside path and renames it over
// path, so the file is whole or as it was.
func writeWhole(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return fmt.Errorf("mcp: make %s: %w", dir, err)
	}
	temp, err := os.CreateTemp(dir, filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("mcp: write %s: %w", path, err)
	}
	_, err = temp.Write(data)
	err = errors.Join(err, temp.Chmod(fileMode), temp.Close())
	if err == nil {
		err = os.Rename(temp.Name(), path)
	}
	if err != nil {
		// [DATA-LOSS] a half-written file never stays beside the person's own.
		_ = os.Remove(temp.Name())
		return fmt.Errorf("mcp: write %s: %w", path, err)
	}
	return nil
}
