package harness

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/proposals"
	"github.com/jinhuang712/gotato/models"
)

// errRememberDisabled refuses /remember while the feature is off.
var errRememberDisabled = models.ErrorOf(models.CodeInvalidArgument, "harness: /remember is disabled; enable experimental.remember first")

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
	b.WriteString("Review the conversation and existing rules already shown in context, then run remember with call for each distinct create, update, or disable rule change you recommend. ")
	b.WriteString("Keep each rule concise, choose required (true for hard constraints, false for soft preferences), priority (high/normal/low), and optional paths globs only when file-specific. ")
	b.WriteString("After that, briefly summarize the queued proposals for the user to approve.")
	return b.String()
}

func (h *Harness) rememberEnabled() bool {
	return h.cfg.Proposals != nil && h.cfg.Experimental != nil && h.cfg.Experimental.EnabledRemember()
}

func (h *Harness) proposeRemember(_ context.Context, session models.SessionID, args contract.RememberArgs) (string, error) {
	if !h.rememberEnabled() {
		return "", errors.New("the experimental remember tool is currently disabled; no proposal was queued")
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
