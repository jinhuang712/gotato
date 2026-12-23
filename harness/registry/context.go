package registry

import (
	"context"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// ContextBuilder puts the static global instruction in front of every request
// of a pinned Session, leaving workspace binding, rules, folder instructions,
// and skills to the Session's append-only context stream so the top-level
// prefix stays invariant across workspaces, hot reloads, and compactions. A
// Session that never pinned keeps the instruction the request came with.
func (r *Registry) ContextBuilder() core.ContextBuilder {
	base := core.FullHistoryContext()
	return core.ContextBuilderFunc(func(ctx context.Context, snapshot core.ContextSnapshot) (core.ModelContext, error) {
		built, err := base.Build(ctx, snapshot)
		if err != nil {
			return built, err
		}
		if r.Held(snapshot.SessionID) != nil {
			built.SystemInstructions, built.System = r.instructionOf(snapshot.SessionID), nil
		} else if built.SystemInstructions == "" && len(built.System) == 0 && len(snapshot.Messages) > 0 {
			// A Session with messages had a pin that is forgotten by now. One with none is a bare Session, whose request stays as it came.
			built.SystemInstructions = r.instructionOf(snapshot.SessionID)
		}
		built.Messages = leadWithSetting(built.Messages)
		return built, nil
	})
}

// instructionOf returns the instruction of session.
func (r *Registry) instructionOf(session models.SessionID) string {
	if r.cfg.BaseInstruction == "" && r.cfg.Subagents != nil && !r.cfg.Subagents(session) {
		return instructionWithoutSubagents()
	}
	return r.baseInstruction()
}

// leadWithSetting moves the notices that say what a Session works with ahead of
// the prompt they were committed after. The model then answers the prompt last,
// and Sessions in the same workspace share a byte-identical prefix up to their
// first prompt. A notice stands behind its prompt before a request holds either,
// so no request changes what an earlier one sent.
func leadWithSetting(msgs []models.Message) []models.Message {
	out := slices.Clone(msgs)
	for i := 0; i < len(out); i++ {
		if !isPrompt(out[i]) {
			continue
		}
		prompt, end := out[i], i+1
		for end < len(out) && isSetting(out[end]) {
			end++
		}
		copy(out[i:], out[i+1:end])
		i = end - 1
		out[i] = prompt
	}
	return out
}

// isSetting reports whether m is a notice of the workspace or of the tools.
func isSetting(m models.Message) bool {
	return m.Role == models.RoleNotice && m.Notice != nil &&
		(m.Notice.Kind == contract.LetterWorkspaceContext || m.Notice.Kind == contract.LetterToolsOffered)
}

// isPrompt reports whether m is a message of the person, and not text the
// runtime writes in a user turn.
func isPrompt(m models.Message) bool {
	if m.Role != models.RoleUser {
		return false
	}
	for _, p := range m.Parts {
		if _, tagged := p.Metadata[core.MetaTag]; tagged {
			return false
		}
	}
	return true
}
