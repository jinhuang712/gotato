package mcppool

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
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

// parsed is the file as it stands: its servers by name, its problems, and any
// fatal store read error that should keep the last known live configuration.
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

// readFile reads the file at path. A missing file names no server; what is
// wrong is a problem, and the entries that are right still count.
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
		out.problems = append(out.problems, fmt.Sprintf("%s cannot be read: %v", contract.MCPFile, err))
		return out
	}
	entries, problems := readEntries(raw)
	out.problems = problems
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		server, problems := readEntry(name, entries[name])
		out.problems = append(out.problems, problems...)
		if server != nil {
			out.servers[name] = *server
		}
	}
	return out
}

// readEntries reads the servers' entries of the file's text, by name, and the
// problems of the file around them.
func readEntries(raw []byte) (map[string]json.RawMessage, []string) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, []string{fmt.Sprintf("%s does not parse: %v", contract.MCPFile, err)}
	}
	var problems []string
	for _, key := range slices.Sorted(maps.Keys(doc)) {
		if key != keyServers {
			problems = append(problems, fmt.Sprintf("%s: the key %q is not read", contract.MCPFile, key))
		}
	}
	var entries map[string]json.RawMessage
	if servers, ok := doc[keyServers]; ok {
		if err := json.Unmarshal(servers, &entries); err != nil {
			problems = append(problems, fmt.Sprintf("%s: %s is not an object of servers", contract.MCPFile, keyServers))
		}
	}
	return entries, problems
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

// versionBytes is how much of a version's hash is kept: enough to tell two
// definitions of one server apart.
const versionBytes = 6

// versionOf is a short text that changes with what a Run is given of a server:
// its definition and the tools turned off. A Session keeps it, to tell its
// model of a change.
func versionOf(def contract.MCPServer, disabledTools []string) string {
	// [SECURITY] the names of env and headers count and their values do not, since a Session stores the version.
	raw, _ := json.Marshal(struct {
		Kind     contract.MCPKind
		Command  string
		Args     []string
		URL      string
		Env      []string
		Headers  []string
		Disabled []string
	}{kindOf(def), def.Command, def.Args, def.URL, slices.Sorted(maps.Keys(def.Env)), slices.Sorted(maps.Keys(def.Headers)), slices.Sorted(slices.Values(disabledTools))})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:versionBytes])
}

var (
	envPlaceholder  = regexp.MustCompile(`^\$(?:[A-Za-z_][A-Za-z0-9_]*|\{[A-Za-z_][A-Za-z0-9_]*\})$`)
	credentialLabel = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

// credentialWarnings points out likely credentials in the fields a route
// returns verbatim.
func credentialWarnings(prefix string, server contract.MCPServer) []string {
	var warnings []string
	warn := func(where, field, moveTo string) {
		// [SECURITY] format only the location of a possible credential, never its value.
		message := fmt.Sprintf("%s may have credentials in %s. Routes show %s as written. Move credentials to %s.", prefix, where, field, moveTo)
		if !slices.Contains(warnings, message) {
			warnings = append(warnings, message)
		}
	}
	for _, where := range urlCredentialLocations(server.URL) {
		warn("url "+where, keyURL, keyHeaders)
	}
	for _, where := range argCredentialLocations(server.Args) {
		warn(where, keyArgs, keyEnv)
	}
	return warnings
}

// argCredentialLocations returns the locations of likely credentials in
// command arguments in argument order.
func argCredentialLocations(args []string) []string {
	var locations []string
	for i := 0; i < len(args); i++ {
		found, skipNext := argLocationsAt(args[i:])
		locations = append(locations, found...)
		if skipNext {
			i++
		}
	}
	return locations
}

func argLocationsAt(args []string) (locations []string, skipNext bool) {
	arg := args[0]
	if isHTTPURL(arg) {
		for _, where := range urlCredentialLocations(arg) {
			locations = append(locations, "args url "+where)
		}
		return locations, false
	}
	if strings.HasPrefix(arg, "-") {
		where, consumedNext := flagCredentialLocation(args)
		if where == "" {
			return nil, false
		}
		return []string{where}, consumedNext && !isHTTPURL(args[1])
	}
	if hasCredentialPrefix(arg) {
		return []string{keyArgs}, false
	}
	return nil, false
}

func isHTTPURL(arg string) bool {
	return strings.HasPrefix(arg, "http://") || strings.HasPrefix(arg, "https://")
}

// flagCredentialLocation checks a flag's assigned value or its next argument.
func flagCredentialLocation(args []string) (where string, consumedNext bool) {
	flag, value, assigned := strings.Cut(args[0], "=")
	if !assigned && len(args) > 1 && !strings.HasPrefix(args[1], "-") {
		value = args[1]
		consumedNext = true
	}
	value = strings.TrimSpace(value)
	if (credentialName(strings.TrimLeft(flag, "-")) && literalValue(value)) || credentialHeader(flag, value) {
		return credentialLocation("args flag", flag, value), consumedNext
	}
	if assigned && hasCredentialPrefix(value) {
		return keyArgs, false
	}
	return "", false
}

// urlCredentialLocations returns userinfo and the names of suspect query
// parameters, in a stable order.
func urlCredentialLocations(raw string) []string {
	u, err := url.Parse(raw)
	// [SECURITY] a URL parsing error may include the raw URL and its credentials.
	if err != nil {
		return nil
	}
	var locations []string
	if u.User != nil {
		locations = append(locations, "userinfo")
	}
	query := u.Query()
	for _, key := range slices.Sorted(maps.Keys(query)) {
		named := credentialName(key)
		for _, value := range query[key] {
			value = strings.TrimSpace(value)
			if literalValue(value) && (named || hasCredentialPrefix(value)) {
				locations = append(locations, credentialLocation("query parameter", key, value))
				break
			}
		}
	}
	return locations
}

func credentialLocation(where, label, value string) string {
	// [SECURITY] a malformed label, token-like label or a label containing the value may expose a credential.
	if !credentialLabel.MatchString(label) || hasCredentialPrefix(strings.TrimLeft(label, "-")) || strings.Contains(label, value) {
		return where
	}
	return fmt.Sprintf("%s %q", where, label)
}

func credentialName(name string) bool {
	name = strings.ToLower(strings.ReplaceAll(name, "-", "_"))
	switch name {
	case "key", "apikey", "api_key", "token", "access_token", "auth", "auth_token", "secret",
		"api_secret", "client_secret", "password", "passwd", "pwd", "bearer", "credential", "pat", "private_key":
		return true
	}
	for _, suffix := range []string{"_api_key", "_token", "_secret", "_password"} {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

func literalValue(value string) bool {
	return value != "" && !envPlaceholder.MatchString(value)
}

func credentialHeader(flag, value string) bool {
	if flag != "-H" && flag != "--header" {
		return false
	}
	name, value, _ := strings.Cut(value, ":")
	switch strings.ToLower(name) {
	case "authorization", "x-api-key", "api-key", "x-auth-token":
		value = strings.TrimSpace(value)
		if credential, ok := bearerValue(value); ok {
			value = credential
		}
		return literalValue(value)
	}
	return false
}

func bearerValue(value string) (string, bool) {
	scheme, credential, found := strings.Cut(value, " ")
	return strings.TrimSpace(credential), found && strings.EqualFold(scheme, "Bearer")
}

func hasCredentialPrefix(value string) bool {
	if credential, ok := bearerValue(value); ok {
		return literalValue(credential)
	}
	for _, prefix := range []string{
		"sk-", "sk_", "ghp_", "gho_", "ghu_", "ghs_", "github_pat_",
		"xoxb-", "xoxp-", "xoxa-", "xoxr-", "xoxs-", "AIza", "AKIA", "glpat-", "npm_", "pypi-",
	} {
		if strings.HasPrefix(value, prefix) {
			return true
		}
	}
	return false
}
