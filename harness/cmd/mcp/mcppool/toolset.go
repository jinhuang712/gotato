package mcppool

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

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
	s.learnDescription()
	return models.ToolSetSpec{Name: s.def.Name, Description: s.description}
}

// learnDescription takes the server's instructions from its connection, the
// first time it gives any. A listing learns them, before any caller reads the
// Spec, and so does a Spec read first. The caller holds the Pool's mu.
//
// [CONTRACT] a reconnect cannot change instructions already used in the prompt.
func (s *server) learnDescription() {
	if s.description == "" && s.set != nil {
		s.description = s.set.Spec().Description
	}
}

// Tools implements models.ToolSet: it starts the server when it is stopped,
// and lists its tools, bounded by the connect timeout. A failure leaves the
// server's tools out of that Run and is kept for the list.
func (v *toolSet) Tools(ctx context.Context) ([]models.Tool, error) {
	s := v.server
	if cached := s.cachedFailure(); cached != nil {
		return nil, cached
	}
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
		if !slices.Contains(v.disabled, t.Spec().ID) {
			out = append(out, &tool{server: s, set: set, Tool: t})
		}
	}
	return out, nil
}

// cachedFailure returns the last connect error while the server is in failure
// backoff so repeated Runs do not each stall on a broken server.
func (s *server) cachedFailure() error {
	s.pool.mu.Lock()
	defer s.pool.mu.Unlock()
	if s.state == contract.MCPStateFailed && s.errText != "" && time.Now().Before(s.retryAfter) {
		return s.named(s.errText)
	}
	return nil
}

// tokensOf is about how much of a model's context a tool of the server takes:
// its definition, under its ID with the server's name.
func (s *server) tokensOf(spec models.ToolSpec) int {
	spec.ID = contract.MCPToolID(s.def.Name, spec.ID)
	return contract.EstimateTokens(len(core.ToolDefinition(spec)))
}

// list lists set's tools and keeps what it found, or why it failed. A caller
// that gives up before the server answered or its time ran out leaves the
// server as it stood.
func (s *server) list(caller context.Context, set *mcp.ToolSet) ([]models.Tool, error) {
	s.waitForLast(caller)
	ctx, cancel := context.WithTimeout(caller, s.pool.connect)
	defer cancel()
	tools, err := set.Tools(ctx)
	if err != nil {
		return nil, s.recordFailure(set, caller, ctx, err)
	}
	s.update(func() { s.keep(set, tools) })
	return tools, nil
}

// recordFailure scrubs err with any captured stdio stderr and updates state
// unless caller itself gave up.
func (s *server) recordFailure(set *mcp.ToolSet, caller, connectCtx context.Context, err error) error {
	// [SECURITY] an error text can quote the command or a header; the values of env and headers never leave.
	text := s.scrub(err.Error())
	if detail := s.stderr.summary(s.scrub); detail != "" {
		text += ": " + detail
	}
	// [FAILURE-CLASS] a caller that gave up, such as a Run that was stopped, says nothing of the server.
	if caller.Err() == nil {
		// [CONCURRENCY] the adapter's own bound ends with connectCtx and can be the first to say so.
		timedOut := connectCtx.Err() != nil || errors.Is(err, context.DeadlineExceeded)
		s.update(func() {
			if s.set == set {
				s.state, s.errText = contract.MCPStateFailed, text
				if timedOut {
					s.retryAfter = time.Now().Add(s.pool.failBackoff)
				}
			}
		})
	}
	return s.named(text)
}

// keep takes in the tools set listed, unless the server stopped since. The
// caller holds the Pool's mu.
func (s *server) keep(set *mcp.ToolSet, tools []models.Tool) {
	if s.set == set {
		s.learnDescription()
		s.state, s.errText, s.retryAfter = contract.MCPStateConnected, "", time.Time{}
		s.known = make([]contract.MCPTool, 0, len(tools))
		for _, t := range tools {
			spec := t.Spec()
			s.known = append(s.known, contract.MCPTool{Name: spec.ID, Description: firstLine(spec.Description), Tokens: s.tokensOf(spec)})
		}
	}
}

// firstLine is the first line of text, trimmed.
func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(line)
}
