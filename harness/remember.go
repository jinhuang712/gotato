package harness

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/refusal"
	"github.com/jinhuang712/gotato/harness/proposals"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// errRememberDisabled refuses /remember while the feature is off.
var errRememberDisabled = models.ErrorOf(models.CodeInvalidArgument, "harness: /remember is disabled; enable experimental.remember first")

// errRememberNextRun refuses a /remember for a Run that started without the
// feature, which a Run keeps until it ends.
var errRememberNextRun = models.ErrorOf(models.CodeInvalidArgument, "harness: /remember works from the next run of this conversation; send it again once this run ends")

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

// rememberEnabled reports whether the feature is on now. It reads a file, so no
// caller holds mu.
func (h *Harness) rememberEnabled() bool {
	return h.cfg.Proposals != nil && h.cfg.Experimental != nil && h.cfg.Experimental.RememberEnabled()
}

// pinRemember gives the admitted Run about to start the feature as it is now,
// and returns it. Turning it on or off counts at the next Run.
func (h *Harness) pinRemember(id string) bool {
	on := h.rememberEnabled()
	h.ledger.withAdmission(id, func(admit *runAdmission) { admit.remember, admit.hasRemember = on, true })
	return on
}

// repinRemember gives run the feature as it is now when run follows on from the
// Run that holds the pin, and reports whether that changed it. A Run keeps the
// pin it has.
func (h *Harness) repinRemember(id string, run models.RunID) (changed bool) {
	followed := h.followsRemember(id, run)
	if followed == nil {
		return false
	}
	on := h.rememberEnabled()
	h.ledger.withAdmission(id, func(admit *runAdmission) {
		// The feature was read with no lock held, so this may be the admission of a later Run.
		if admit == followed {
			changed = admit.remember != on
			admit.remember, admit.rememberRun = on, run
		}
	})
	return changed
}

// followsRemember returns the admission of the Session when its pin belongs to
// a Run before run. A pin that no Run has yet becomes that of run.
func (h *Harness) followsRemember(id string, run models.RunID) (followed *runAdmission) {
	h.ledger.withAdmission(id, func(admit *runAdmission) {
		switch {
		case !admit.hasRemember, run == "", admit.rememberRun == run:
		case admit.rememberRun == "":
			admit.rememberRun = run
		default:
			followed = admit
		}
	})
	return followed
}

// rememberOffered reports whether the Session has the remember tool: as its Run
// pinned it, or as the feature is now when no Run did.
func (h *Harness) rememberOffered(id string) bool {
	if on, pinned := h.pinnedRemember(id); pinned {
		return on
	}
	return h.rememberEnabled()
}

func (h *Harness) pinnedRemember(id string) (on, pinned bool) {
	h.ledger.withAdmission(id, func(admit *runAdmission) { on, pinned = admit.remember, admit.hasRemember })
	return on, pinned
}

// queuedRemember reports whether the Run in flight of the Session can carry out
// a /remember sent now, or refuses it. Once that Run has ended the message goes
// to the next one, which pins the feature again.
func (h *Harness) queuedRemember(ctx context.Context, id string) error {
	if !h.rememberEnabled() {
		return errRememberDisabled
	}
	if h.rememberOffered(id) {
		return nil
	}
	if err := h.waitForEnding(ctx, id); !errors.Is(err, host.ErrBusy) {
		return err
	}
	// [CONTRACT] a Run that started without remember is not told to call it.
	return errRememberNextRun
}

func (h *Harness) proposeRemember(_ context.Context, session models.SessionID, args contract.RememberArgs) (string, error) {
	if !h.rememberOffered(string(session)) {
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
		// The model reads what is wrong, and the code of the error is a Client's.
		return "", errors.New(refusal.Text(err))
	}
	h.hub.send(contract.NoticeRuleProposals)
	if dedup {
		return fmt.Sprintf("An equivalent pending rule proposal already exists (%s) for %s rule %q (%s). It awaits user approval without blocking this session.", prop.ID, prop.Scope, prop.Slug, prop.Action), nil
	}
	return fmt.Sprintf("Queued rule proposal %s (%s %s rule %q) for user approval without blocking this session.", prop.ID, prop.Action, prop.Scope, prop.Slug), nil
}
