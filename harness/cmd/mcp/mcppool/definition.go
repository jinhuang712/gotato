package mcppool

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

// maxNameBytes bounds a server's name. The name and a tool's own name make
// the name a provider sees, which providers cut at 64 characters, so the
// server's part leaves the tool's most of it.
const maxNameBytes = 32

// serverName is what a server's name may be: the characters every provider
// accepts in a tool's name, since the name is the first part of each, and no
// dot, which ends the server's part of a tool's ID.
var serverName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// checked is s as the Pool uses it: a copy, with its command and URL trimmed.
// The error refuses one that cannot be a server.
func checked(s contract.MCPServer) (contract.MCPServer, error) {
	s = cloneServer(s)
	s.Command, s.URL = strings.TrimSpace(s.Command), strings.TrimSpace(s.URL)
	return s, errors.Join(checkName(s.Name), checkParts(s))
}

// checkName refuses a name that cannot be the first part of a tool's name.
func checkName(name string) error {
	switch {
	case name == "":
		return errors.New("the name is blank")
	case !serverName.MatchString(name):
		return errors.New("the name may hold only letters, digits, '_' and '-'")
	case len(name) > maxNameBytes:
		return fmt.Errorf("the name is longer than %d characters", maxNameBytes)
	case name == contract.SkillGroup:
		return errors.New("the name is taken: it is that of the skills")
	}
	return nil
}

// checkParts refuses an entry with neither or both of a command and a URL,
// or with the settings of the other kind.
func checkParts(s contract.MCPServer) error {
	hasCommand, hasURL := s.Command != "", s.URL != ""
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

// kindOf is how a server is reached.
func kindOf(s contract.MCPServer) contract.MCPKind {
	if strings.TrimSpace(s.URL) != "" {
		return contract.MCPKindHTTP
	}
	return contract.MCPKindStdio
}

// cloneServer returns a deep copy of s, so that no change of a caller or a
// Store reaches the servers of a Run.
func cloneServer(s contract.MCPServer) contract.MCPServer {
	s.Args = slices.Clone(s.Args)
	s.Env = maps.Clone(s.Env)
	s.Headers = maps.Clone(s.Headers)
	s.DisabledTools = slices.Clone(s.DisabledTools)
	return s
}

// same reports whether two definitions start the same server. The tools
// turned off are no part of it: a server stays as it is when they change, and
// gives the next Run the tools that are on then.
func same(a, b contract.MCPServer) bool {
	return a.Name == b.Name && a.Command == b.Command && slices.Equal(a.Args, b.Args) && maps.Equal(a.Env, b.Env) &&
		a.URL == b.URL && maps.Equal(a.Headers, b.Headers) && a.Disabled == b.Disabled
}
