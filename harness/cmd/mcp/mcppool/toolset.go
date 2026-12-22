package mcppool

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/adapters/mcp"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// toolSet pins the tools visible to a Run while sharing the server connection.
type toolSet struct {
	*server
	disabled []string
}

var _ models.ToolSet = (*toolSet)(nil)

// Spec implements models.ToolSet.
func (s *server) Spec() models.ToolSetSpec {
	s.pool.mu.Lock()
	defer s.pool.mu.Unlock()
	// [CONTRACT] a reconnect cannot change instructions already used in the prompt.
	if s.description == "" && s.set != nil {
		s.description = s.set.Spec().Description
	}
	return models.ToolSetSpec{Name: s.def.Name, Description: s.description}
}

// Tools implements models.ToolSet: it starts the server when it is stopped,
// and lists its tools, bounded by the connect timeout. A failure leaves the
// server's tools out of that Run and is kept for the list.
func (v *toolSet) Tools(ctx context.Context) ([]models.Tool, error) {
	s := v.server
	set, err := s.begin()
	if err != nil {
		return nil, err
	}
	defer s.end()
	tools, err := s.list(ctx, set)
	if err != nil {
		return nil, err
	}
	out := make([]models.Tool, 0, len(tools))
	for _, t := range tools {
		if spec := t.Spec(); !slices.Contains(v.disabled, spec.ID) {
			out = append(out, &tool{server: s, spec: spec, set: set, inner: t})
		}
	}
	return out, nil
}

// bytesPerToken is the bytes the runtime counts as one token of a request.
const bytesPerToken = 4

// tokensOf is about how much of a model's context a tool of the server takes:
// its definition, under its ID with the server's name.
func (s *server) tokensOf(spec models.ToolSpec) int {
	spec.ID = s.def.Name + "." + spec.ID
	return (len(core.ToolDefinition(spec)) + bytesPerToken - 1) / bytesPerToken
}

// list lists set's tools and keeps what it found, or why it failed. A caller
// that gives up before the server answered or its time ran out leaves the
// server as it stood.
func (s *server) list(caller context.Context, set *mcp.ToolSet) ([]models.Tool, error) {
	ctx, cancel := context.WithTimeout(caller, s.pool.connectTimeout())
	defer cancel()
	tools, err := set.Tools(ctx)
	if err != nil {
		// [SECURITY] an error text can quote the command or a header; the values of env and headers never leave.
		text := s.scrub(err.Error())
		// [FAILURE-CLASS] a caller that gave up, such as a Run that was stopped, says nothing of the server.
		if caller.Err() == nil {
			s.update(func() {
				if s.set == set {
					s.state, s.errText = contract.MCPStateFailed, text
				}
			})
		}
		return nil, errors.New(text)
	}
	s.update(func() { s.keep(set, tools) })
	return tools, nil
}

// keep takes in the tools set listed, unless the server stopped since. The
// caller holds the Pool's mu.
func (s *server) keep(set *mcp.ToolSet, tools []models.Tool) {
	if s.set == set {
		// [CONTRACT] discovery fills the catalog description before any caller reads Spec.
		if s.description == "" {
			s.description = set.Spec().Description
		}
		s.state, s.errText, s.listedFrom = contract.MCPStateConnected, "", set
		s.tools = make(map[string]models.Tool, len(tools))
		s.known = make([]contract.MCPTool, 0, len(tools))
		for _, t := range tools {
			spec := t.Spec()
			s.tools[spec.ID] = t
			s.known = append(s.known, contract.MCPTool{Name: spec.ID, Description: firstLine(spec.Description), Tokens: s.tokensOf(spec)})
		}
	}
}

// firstLine is the first line of text, trimmed.
func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(line)
}
