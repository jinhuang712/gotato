package mcppool

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The keys of the file the Pool reads.
const (
	keyServers  = "mcpServers"
	keyCommand  = "command"
	keyArgs     = "args"
	keyEnv      = "env"
	keyURL      = "url"
	keyHeaders  = "headers"
	keyDisabled = "disabled"
	// keyDisabledTools lists the tools of the server that are turned off.
	keyDisabledTools = "disabledTools"
	// keyType is the kind some READMEs write beside the command or the URL;
	// it is read only to check that it says the same.
	keyType = "type"
)

// maxNameBytes bounds a server's name. The name and a tool's own name make
// the name a provider sees, which providers cut at 64 characters, so the
// server's part leaves the tool's most of it.
const maxNameBytes = 32

// serverName is what a server's name may be: the characters every provider
// accepts in a tool's name, since the name is the first part of each, and no
// dot, which ends the server's part of a tool's ID.
var serverName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// knownKeys are the keys an entry may hold.
var knownKeys = []string{keyCommand, keyArgs, keyEnv, keyURL, keyHeaders, keyDisabled, keyDisabledTools, keyType}

// typeKinds are the values of keyType, and the kind each says.
var typeKinds = map[string]contract.MCPKind{
	string(contract.MCPKindStdio): contract.MCPKindStdio,
	string(contract.MCPKindHTTP):  contract.MCPKindHTTP,
	"streamable-http":             contract.MCPKindHTTP,
	"streamableHttp":              contract.MCPKindHTTP,
}

// parsed is what is configured as it stands: its servers by name and its
// problems. err is why nothing can be said of the servers, which then stay as
// they were; it is one of the problems too.
type parsed struct {
	servers  map[string]contract.MCPServer
	problems []string
	err      error
}

// cloneServer returns a deep copy of s so Pool state cannot alias caller or
// Store slices and maps across concurrent mutations.
func cloneServer(s contract.MCPServer) contract.MCPServer {
	s.Args = slices.Clone(s.Args)
	s.Env = maps.Clone(s.Env)
	s.Headers = maps.Clone(s.Headers)
	s.DisabledTools = slices.Clone(s.DisabledTools)
	return s
}

// readFile reads the file at path. A missing file names no server.
func readFile(path string) parsed {
	out := parsed{servers: map[string]contract.MCPServer{}}
	if path == "" {
		return out
	}
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return out
	case err != nil:
		return unread("%s cannot be read: %v", contract.MCPFile, err)
	}
	return readText(raw)
}

// readText reads the servers of the file's text. An entry that is wrong is a
// problem, and those that are right still count.
func readText(raw []byte) parsed {
	out := parsed{servers: map[string]contract.MCPServer{}}
	if len(bytes.TrimSpace(raw)) == 0 {
		return out
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return unread("%s does not parse: %v", contract.MCPFile, err)
	}
	var entries map[string]json.RawMessage
	if servers, ok := doc[keyServers]; ok && json.Unmarshal(servers, &entries) != nil {
		return unread("%s: %s is not an object of servers", contract.MCPFile, keyServers)
	}
	for _, key := range slices.Sorted(maps.Keys(doc)) {
		if key != keyServers {
			out.problems = append(out.problems, fmt.Sprintf("%s: the key %q is not read", contract.MCPFile, key))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		server, problems := readEntry(name, entries[name])
		out.problems = append(out.problems, problems...)
		if server != nil {
			out.servers[name] = *server
		}
	}
	return out
}

// unread is a file whose servers cannot be told, and why.
func unread(format string, args ...any) parsed {
	why := fmt.Sprintf(format, args...)
	return parsed{problems: []string{why}, err: fail(ErrInvalid, "%s", why)}
}

// fileServer is one entry as the file holds it.
type fileServer struct {
	Command  string            `json:"command"`
	Args     []string          `json:"args"`
	Env      map[string]string `json:"env"`
	URL      string            `json:"url"`
	Headers  map[string]string `json:"headers"`
	Disabled bool              `json:"disabled"`
	Type     string            `json:"type"`
	// DisabledTools is the key keyDisabledTools.
	DisabledTools []string `json:"disabledTools"`
}

// readEntry reads one server of the file, or nil when it cannot count, and the
// problems of it. An unknown key is left out and the entry still counts.
func readEntry(name string, raw json.RawMessage) (*contract.MCPServer, []string) {
	prefix := fmt.Sprintf("%s: the server %q", contract.MCPFile, name)
	if err := checkName(name); err != nil {
		return nil, []string{prefix + ": " + err.Error()}
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return nil, []string{prefix + " is not an object"}
	}
	var problems []string
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		if !slices.Contains(knownKeys, key) {
			problems = append(problems, fmt.Sprintf("%s: the key %q is not read", prefix, key))
		}
	}
	var entry fileServer
	if err := json.Unmarshal(raw, &entry); err != nil {
		return nil, append(problems, fmt.Sprintf("%s cannot be read: %v", prefix, err))
	}
	server := contract.MCPServer{
		Name: name, Command: strings.TrimSpace(entry.Command), Args: entry.Args, Env: entry.Env,
		URL: strings.TrimSpace(entry.URL), Headers: entry.Headers, Disabled: entry.Disabled, DisabledTools: entry.DisabledTools,
	}
	if err := errors.Join(checkServer(server), checkType(entry.Type, kindOf(server))); err != nil {
		return nil, append(problems, prefix+": "+err.Error())
	}
	return &server, append(problems, credentialWarnings(prefix, server)...)
}

// checkName refuses a name that cannot be the first part of a tool's name.
func checkName(name string) error {
	switch {
	case name == "":
		return errors.New("the name is blank")
	case len(name) > maxNameBytes:
		return fmt.Errorf("the name is longer than %d characters", maxNameBytes)
	case name == contract.SkillGroup:
		return errors.New("the name is taken: it is that of the skills")
	case !serverName.MatchString(name):
		return errors.New("the name may hold only letters, digits, '_' and '-'")
	}
	return nil
}

// checkServer refuses an entry with neither or both of a command and a URL,
// or with the settings of the other kind.
func checkServer(s contract.MCPServer) error {
	hasCommand, hasURL := strings.TrimSpace(s.Command) != "", strings.TrimSpace(s.URL) != ""
	switch {
	case hasCommand && hasURL:
		return errors.New("it has both a command and a url; give one")
	case !hasCommand && !hasURL:
		return errors.New("it has neither a command nor a url")
	case hasCommand && len(s.Headers) > 0:
		return errors.New("a command takes env, not headers")
	case hasURL && (len(s.Args) > 0 || len(s.Env) > 0):
		return errors.New("a url takes headers, not args or env")
	}
	return nil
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

// kindOf is how a server is reached.
func kindOf(s contract.MCPServer) contract.MCPKind {
	if strings.TrimSpace(s.URL) != "" {
		return contract.MCPKindHTTP
	}
	return contract.MCPKindStdio
}

// same reports whether two definitions start the same server. The tools
// turned off are no part of it: a server stays as it is when they change, and
// gives the next Run the tools that are on then.
func same(a, b contract.MCPServer) bool {
	return a.Name == b.Name && a.Command == b.Command && slices.Equal(a.Args, b.Args) && maps.Equal(a.Env, b.Env) &&
		a.URL == b.URL && maps.Equal(a.Headers, b.Headers) && a.Disabled == b.Disabled
}
