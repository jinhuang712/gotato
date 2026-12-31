package mcppool

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/problem"
	"github.com/jinhuang712/gotato/harness/internal/refusal"
	"github.com/jinhuang712/gotato/harness/internal/settingsfile"
)

// The keys of the file that are reached by name.
const (
	keyServers       = "mcpServers"
	keyDisabled      = "disabled"
	keyDisabledTools = "disabledTools"
	keyEnv           = "env"
	keyHeaders       = "headers"
)

// fileStore keeps the servers in the person's contract.MCPFile, in the form
// the servers' READMEs show, and leaves what else the person wrote as it is.
type fileStore struct{ file settingsfile.File }

var _ Store = fileStore{}

// fileEntry is one server as the file holds it.
type fileEntry struct {
	Command       string            `json:"command,omitempty"`
	Args          []string          `json:"args,omitempty"`
	Env           map[string]string `json:"env,omitempty"`
	URL           string            `json:"url,omitempty"`
	Headers       map[string]string `json:"headers,omitempty"`
	Disabled      bool              `json:"disabled,omitempty"`
	DisabledTools []string          `json:"disabledTools,omitempty"`
	// Type is the kind some READMEs write beside the command or the URL. It is
	// read only to check that it says the same, and never written.
	Type string `json:"type,omitempty"`
}

// entryKeys are the keys an entry may hold.
var entryKeys = []string{"command", "args", keyEnv, "url", keyHeaders, keyDisabled, keyDisabledTools, "type"}

// server is the entry of a name as a definition.
func (e fileEntry) server(name string) contract.MCPServer {
	return contract.MCPServer{
		Name: name, Command: e.Command, Args: e.Args, Env: e.Env, URL: e.URL, Headers: e.Headers,
		Disabled: e.Disabled, DisabledTools: e.DisabledTools,
	}
}

// Load implements Store. An entry that cannot be read is a problem, and the
// others still count.
func (f fileStore) Load() (servers map[string]contract.MCPServer, problems []contract.Problem, err error) {
	path := f.file.Path()
	keys, entries, err := f.read()
	if err != nil {
		return nil, []contract.Problem{problem.Of(path, err)}, refusal.Of(ErrInvalid, "%v", err)
	}
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		if key != keyServers {
			problems = append(problems, contract.Problem{Path: path, Why: fmt.Sprintf("the key %q is not read", key)})
		}
	}
	servers = make(map[string]contract.MCPServer, len(entries))
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		entry, unread, err := readEntry(entries[name])
		if err == nil {
			servers[name] = entry.server(name)
		} else {
			unread = append(unread, err)
		}
		for _, wrong := range unread {
			problems = append(problems, contract.Problem{Path: path, Why: fmt.Sprintf("the server %q: %v", name, wrong)})
		}
	}
	return servers, problems, nil
}

// read is the keys of the file and the entries of its servers, not read yet.
func (f fileStore) read() (keys, entries map[string]json.RawMessage, err error) {
	doc, err := f.file.Read()
	if err != nil {
		return nil, nil, err
	}
	named := func(err error) error {
		return fmt.Errorf("%s: %w", contract.MCPFile, problem.FileError{Path: f.file.Path(), Err: err})
	}
	if _, err := doc.Decode(&keys); err != nil {
		return nil, nil, named(err)
	}
	if _, err := doc.Decode(&entries, keyServers); err != nil {
		return nil, nil, named(err)
	}
	return keys, entries, nil
}

// readEntry reads one entry. An unknown key is named in unread and the entry
// still counts; with an error it does not.
func readEntry(raw json.RawMessage) (entry fileEntry, unread []error, err error) {
	var keys map[string]json.RawMessage
	if json.Unmarshal(raw, &keys) != nil {
		return fileEntry{}, nil, errors.New("it is not an object")
	}
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		if !slices.Contains(entryKeys, key) {
			unread = append(unread, fmt.Errorf("the key %q is not read", key))
		}
	}
	if err := json.Unmarshal(raw, &entry); err != nil {
		return fileEntry{}, unread, fmt.Errorf("it cannot be read: %w", err)
	}
	return entry, unread, checkType(entry.Type, kindOf(entry.server("")))
}

// typeKinds are the values an entry's type may have, and the kind each says.
var typeKinds = map[string]contract.MCPKind{
	string(contract.MCPKindStdio): contract.MCPKindStdio,
	string(contract.MCPKindHTTP):  contract.MCPKindHTTP,
	"streamable-http":             contract.MCPKindHTTP,
	"streamableHttp":              contract.MCPKindHTTP,
}

// checkType refuses a type that says another kind than the entry's, or a
// transport that is not built, such as SSE.
func checkType(typ string, kind contract.MCPKind) error {
	if typ == "" {
		return nil
	}
	said, ok := typeKinds[typ]
	if !ok {
		return fmt.Errorf("the type %q is not one Gotato speaks; it speaks stdio and http (streamable HTTP)", typ)
	}
	if said != kind {
		return fmt.Errorf("the type %q does not match the entry, which is %s", typ, kind)
	}
	return nil
}

// Put implements Store.
func (f fileStore) Put(s contract.MCPServer) error {
	return f.file.Change(func(doc *settingsfile.Document) error {
		return doc.Set(fileEntry{
			Command: s.Command, Args: s.Args, Env: s.Env, URL: s.URL, Headers: s.Headers,
			Disabled: s.Disabled, DisabledTools: s.DisabledTools,
		}, keyServers, s.Name)
	})
}

// Change implements Store. It keeps every other key of the entry as it was.
func (f fileStore) Change(name string, c contract.ChangeMCPServer) error {
	return f.changeEntry(name, func(doc *settingsfile.Document) error {
		var entry map[string]json.RawMessage
		if _, err := doc.Decode(&entry, keyServers, name); err != nil {
			return err
		}
		if entry == nil {
			return refusal.Of(ErrInvalid, "the server %q of %s is null; fix it first", name, contract.MCPFile)
		}
		secrets := keyEnv
		if _, http := entry["url"]; http {
			secrets = keyHeaders
		}
		if err := setSecrets(doc, c.Secrets, keyServers, name, secrets); err != nil {
			return err
		}
		if err := turnServer(doc, c.Disabled, keyServers, name, keyDisabled); err != nil {
			return err
		}
		return turnTools(doc, c.Tools, keyServers, name, keyDisabledTools)
	})
}

// Remove implements Store.
func (f fileStore) Remove(name string) error {
	return f.changeEntry(name, func(doc *settingsfile.Document) error {
		doc.Delete(keyServers, name)
		return nil
	})
}

// changeEntry lets edit change the file, which has to hold an entry of the
// name.
func (f fileStore) changeEntry(name string, edit func(doc *settingsfile.Document) error) error {
	return f.file.Change(func(doc *settingsfile.Document) error {
		var entries map[string]json.RawMessage
		if _, err := doc.Decode(&entries, keyServers); err != nil {
			return err
		}
		if _, ok := entries[name]; !ok {
			return refusal.Of(ErrNotFound, "no server %q in %s", name, contract.MCPFile)
		}
		return edit(doc)
	})
}

// setSecrets puts each of secrets under its name in the object at path.
func setSecrets(doc *settingsfile.Document, secrets map[string]string, path ...string) error {
	for _, name := range slices.Sorted(maps.Keys(secrets)) {
		if err := doc.Set(secrets[name], append(slices.Clone(path), name)...); err != nil {
			return err
		}
	}
	return nil
}

// turnServer puts at path that a server is off. The key leaves the entry when
// the server is on, and stays as it is when disabled is nil.
func turnServer(doc *settingsfile.Document, disabled *bool, path ...string) error {
	if disabled == nil {
		return nil
	}
	doc.Delete(path...)
	if !*disabled {
		return nil
	}
	return doc.Set(true, path...)
}

// turnTools turns each tool of turn off, with false, or on, in the list at
// path of the tools that are off: each once, sorted. The list leaves the entry
// when it is empty.
func turnTools(doc *settingsfile.Document, turn map[string]bool, path ...string) error {
	if len(turn) == 0 {
		return nil
	}
	var off []string
	if _, err := doc.Decode(&off, path...); err != nil {
		return err
	}
	off = slices.DeleteFunc(off, func(name string) bool { _, turned := turn[name]; return turned })
	for name, on := range turn {
		if !on {
			off = append(off, name)
		}
	}
	if len(off) == 0 {
		doc.Delete(path...)
		return nil
	}
	slices.Sort(off)
	return doc.Set(off, path...)
}
