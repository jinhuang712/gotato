package harness

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/proposals"
	"github.com/jinhuang712/gotato/harness/protocol"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

const (
	rememberStateOn  = "on"
	rememberStateOff = "off"
)

// parseRememberSlash reports whether text invokes the /remember slash command
// and returns the optional trailing user note.
func parseRememberSlash(text string) (note string, ok bool) {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, contract.RememberCommand) {
		return "", false
	}
	rest := trimmed[len(contract.RememberCommand):]
	if rest == "" {
		return "", true
	}
	r, _ := utf8.DecodeRuneInString(rest)
	if !unicode.IsSpace(r) {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

// rememberMessage returns the message of text, a /remember with its note, as
// the model reads it: the person's words, then what they ask of it.
func rememberMessage(text, note, workspace string) string {
	return contract.JoinRemember(text, rememberInstructions(note, workspace))
}

func rememberInstructions(note, workspace string) string {
	var b strings.Builder
	b.WriteString("The user invoked /remember to distill durable Gotato behavioral rules from this conversation.\n")
	if note != "" {
		b.WriteString("The words after /remember say what the user wants kept.\n")
	}
	if workspace == "" {
		b.WriteString("This conversation is unbound (no bound workspace), so use scope=\"global\" for any proposed rule.\n")
	} else {
		fmt.Fprintf(&b, "Current workspace: %s. Use scope=\"global\" for user-wide preferences or scope=\"workspace\" for rules specific to this workspace.\n", workspace)
	}
	b.WriteString("Review the conversation and existing rules already shown in context, then call the remember tool for each distinct create, update, or disable rule change you recommend. ")
	b.WriteString("Keep each rule concise, choose required (true for hard constraints, false for soft preferences), priority (high/normal/low), and optional paths globs only when file-specific. ")
	b.WriteString("After calling remember, briefly summarize the queued proposals for the user to approve.")
	return b.String()
}

func (h *Harness) rememberEnabled() bool {
	return h.cfg.Experimental != nil && h.cfg.Experimental.EnabledRemember()
}

func (h *Harness) rememberFrozenState(id string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if f := h.sessions[id]; f != nil {
		return f.rememberFrozen
	}
	return ""
}

func (h *Harness) isRememberTombstoned(id string) bool {
	return h.rememberFrozenState(id) == rememberStateOn && !h.rememberEnabled()
}

// freezeRemember freezes the Session's remember tool exposure if it is not yet
// frozen (new Session, rewound-to-empty, or freshly compacted).
func (h *Harness) freezeRemember(id string) string {
	state := rememberStateOff
	if h.rememberEnabled() && h.cfg.Proposals != nil {
		state = rememberStateOn
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	f := h.sessions[id]
	if f == nil {
		return state
	}
	if f.rememberFrozen != "" {
		return f.rememberFrozen
	}
	f.rememberFrozen = state
	if f.rawRemember != state {
		f.rememberDirty = true
	}
	return state
}

func (h *Harness) resetRememberFreeze(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if f := h.sessions[id]; f != nil {
		f.rememberFrozen = ""
		f.rememberDirty = false
	}
}

// rebaseRememberTool updates the Session's frozen remember tool exposure after
// compaction to match the current live experimental toggle.
func (h *Harness) rebaseRememberTool(id string) bool {
	if h.cfg.Experimental == nil && h.cfg.Proposals == nil {
		return false
	}
	want := rememberStateOff
	if h.rememberEnabled() && h.cfg.Proposals != nil {
		want = rememberStateOn
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	f := h.sessions[id]
	if f == nil || f.rememberFrozen == want {
		return false
	}
	f.rememberFrozen = want
	f.rememberDirty = true
	return true
}

// sessionRememberSource supplies the experimental remember tool only to
// Sessions whose frozen Turn-1 (or rebased) state is rememberStateOn, keeping
// the request tool prefix strictly append-only when toggled mid-Session.
type sessionRememberSource struct{ h *Harness }

var _ core.ToolSource = sessionRememberSource{}

func (s sessionRememberSource) Tools(ctx context.Context) ([]models.Tool, error) {
	id := string(host.SessionIDFromContext(ctx))
	if id == "" || s.h.cfg.Proposals == nil {
		return nil, nil
	}
	if s.h.rememberFrozenState(id) != rememberStateOn {
		return nil, nil
	}
	return []models.Tool{protocol.Remember(s.h.proposeRemember)}, nil
}

func (h *Harness) proposeRemember(_ context.Context, session models.SessionID, args contract.RememberArgs) (string, error) {
	if !h.rememberEnabled() {
		return "", errors.New("the experimental remember tool is currently disabled; no proposal was queued")
	}
	if h.cfg.Proposals == nil {
		return "", errors.New("the Daemon has no rule proposal queue configured")
	}
	ws, err := h.Workspace(session)
	if err != nil {
		return "", err
	}
	prop, dedup, err := h.cfg.Proposals.Enqueue(proposals.EnqueueRequest{
		SessionID: string(session),
		Workspace: ws,
		Args:      args,
	})
	if err != nil {
		return "", err
	}
	h.hub.send(contract.NoticeRuleProposals)
	if dedup {
		return fmt.Sprintf("An equivalent pending rule proposal already exists (%s) for %s rule %q (%s). It awaits user approval without blocking this session.", prop.ID, prop.Scope, prop.Slug, prop.Action), nil
	}
	return fmt.Sprintf("Queued rule proposal %s (%s %s rule %q) for user approval without blocking this session.", prop.ID, prop.Action, prop.Scope, prop.Slug), nil
}

// precheckRememberSlash rejects an ineligible /remember Run BEFORE goBack or
// notice writes can durably mutate the Session Record.
func (h *Harness) precheckRememberSlash(ctx context.Context, id string, run plannedRun) error {
	if !run.rememberSlash {
		return nil
	}
	if !h.rememberEnabled() {
		return models.ErrorOf(models.CodeInvalidArgument, "harness: /remember is disabled; enable experimental.remember first")
	}
	if h.rememberFrozenState(id) != rememberStateOff {
		return nil
	}
	if h.willResetRememberFreeze(ctx, id, run) {
		return nil
	}
	return errRememberUnavailableUntilCompacted()
}

func (h *Harness) willResetRememberFreeze(ctx context.Context, id string, run plannedRun) bool {
	if run.prompt.After != "" {
		return false
	}
	if run.prompt.Before != "" {
		events, err := h.runner.Events(ctx, id)
		if err != nil {
			return true // defer to goBack for canonical error without premature rejection
		}
		empty, found := rewindLeavesEmptyHistory(events, models.MessageID(run.prompt.Before))
		return !found || empty
	}
	if h.hasPendingClosed(id) || h.compactedWithoutBaseline(ctx, id) {
		return true
	}
	if run.facts.forked {
		if doc, err := h.runner.Record(ctx, id); err == nil && len(doc.Messages) == 0 {
			return true
		}
	}
	return false
}

func rewindLeavesEmptyHistory(events []core.Event, before models.MessageID) (empty, found bool) {
	msgCount := 0
	runStartCount := 0
	firstInRun := false
	for _, ev := range events {
		switch e := ev.(type) {
		case core.SessionCreated:
			msgCount = len(e.Messages)
		case core.SessionRewound:
			msgCount = len(e.Messages) + len(e.Segments)
		case core.RunStarted:
			runStartCount = msgCount
			firstInRun = true
		case core.MessageCommitted:
			if firstInRun && e.Message.ID == before {
				return runStartCount == 0, true
			}
			firstInRun = false
			msgCount++
		case core.ReplyEnded, core.ReplyCutOff, core.NoticeCommitted, core.ToolResultCommitted:
			msgCount++
		}
	}
	return false, false
}

func errRememberUnavailableUntilCompacted() error {
	return models.ErrorOf(models.CodeInvalidArgument, "harness: /remember is unavailable in this session until it is compacted because the session started while experimental.remember was disabled")
}

func (h *Harness) validateRememberBeforeRun(ctx context.Context, id string, run plannedRun) error {
	if h.compactedWithoutBaseline(ctx, id) {
		h.resetRememberFreeze(id)
	}
	state := h.freezeRemember(id)
	if !run.rememberSlash {
		return nil
	}
	if !h.rememberEnabled() {
		return models.ErrorOf(models.CodeInvalidArgument, "harness: /remember is disabled; enable experimental.remember first")
	}
	if state != rememberStateOn {
		return errRememberUnavailableUntilCompacted()
	}
	return nil
}

func (h *Harness) compactedWithoutBaseline(ctx context.Context, id string) bool {
	if h.cfg.Versions == nil {
		return false
	}
	doc, err := h.runner.Record(ctx, id)
	if err != nil || len(doc.Segments) == 0 {
		return false
	}
	return !hasFullWorkspaceBaseline(docTail(doc))
}
