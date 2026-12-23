package mcp

import (
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// The reasons a tool is skipped for.
const (
	skippedNoName         = "the server listed a tool with no name"
	skippedRepeated       = "the server listed the name more than once; the first is kept"
	skippedByFilter       = "filtered"
	skippedFilterPanicked = "the tool filter panicked; the tool is left out"
	skippedRenamePanicked = "the tool rename panicked; the tool is left out"
	skippedNoNewName      = "the tool rename gave an empty name"
	skippedNameTaken      = "the name the Model would see is another tool's; the first is kept"
)

// vet makes the tools of a server's list, and says which of them the ToolSet
// does not offer and why.
func (s *ToolSet) vet(listed []*sdk.Tool) (offered []*tool, skipped []SkippedTool) {
	// The names the Model sees must differ: a rename can give two tools one
	// name, or a server name that another tool was renamed to.
	seen, taken := map[string]bool{}, map[string]bool{}
	for _, t := range listed {
		// [CONTRACT] one bad entry must not take the server's good tools; Skipped reports it.
		if t == nil || strings.TrimSpace(t.Name) == "" {
			skipped = append(skipped, SkippedTool{Reason: skippedNoName})
			continue
		}
		if seen[t.Name] {
			skipped = append(skipped, SkippedTool{Name: t.Name, Reason: skippedRepeated})
			continue
		}
		seen[t.Name] = true
		name, reason := s.offer(t)
		if reason == "" && taken[name] {
			reason = skippedNameTaken
		}
		if reason != "" {
			skipped = append(skipped, SkippedTool{Name: t.Name, Reason: reason})
			continue
		}
		taken[name] = true
		offered = append(offered, newTool(s, t, name))
	}
	return offered, skipped
}

// offer asks the host's filter and rename about t. It returns the name the
// Model sees, or the reason why the tool is left out.
func (s *ToolSet) offer(t *sdk.Tool) (name, reason string) {
	if s.cfg.filter != nil {
		keep, panicked := guarded(func() bool { return s.cfg.filter(t) })
		if panicked {
			return "", skippedFilterPanicked
		}
		if !keep {
			return "", skippedByFilter
		}
	}
	if s.cfg.rename == nil {
		return t.Name, ""
	}
	renamed, panicked := guarded(func() string { return s.cfg.rename(t.Name) })
	if panicked {
		return "", skippedRenamePanicked
	}
	if strings.TrimSpace(renamed) == "" {
		return "", skippedNoNewName
	}
	return renamed, ""
}

// guarded calls the host's code. (The guard of the core is not exported, so it
// is repeated here.)
func guarded[T any](call func() T) (value T, panicked bool) {
	defer func() {
		// [LIVENESS] a panic in the host's filter or rename costs one tool and not the process.
		if recover() != nil {
			var none T
			value, panicked = none, true
		}
	}()
	return call(), false
}
