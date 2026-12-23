package window

import (
	"cmp"
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/client"
)

// This file writes what failed as the person reads it: what could not be
// done, and the Daemon's reason.

// daemonReason is why the Daemon refused, as it says it, or that there is no
// Daemon, and "" when nobody said why.
func daemonReason(err error) string {
	if errors.Is(err, errNoDaemon) {
		return err.Error()
	}
	if refused, ok := errors.AsType[*client.Error](err); ok {
		return refused.Message
	}
	return ""
}

// problemOf is a failure in the person's words: what could not be done, and
// the reason when there is one.
func problemOf(failed string, err error) string { return withReason(failed, daemonReason(err)) }

// sentence is a text that ends as a sentence does.
func sentence(text string) string {
	if text == "" || strings.ContainsAny(text[len(text)-1:], ".!?") || strings.HasSuffix(text, "…") {
		return text
	}
	return text + "."
}

// withReason is what could not be done, with the heart of the reason.
func withReason(failed, reason string) string {
	if reason == "" {
		return sentence(failed)
	}
	return sentence(failed + ": " + heartOf(reason))
}

// heartOf is the last part of a reason: what the packages it came through put
// before it tells the person nothing.
func heartOf(reason string) string {
	if _, heart, ok := strings.CutLast(reason, ": "); ok {
		return heart
	}
	return reason
}

// reasonOf is the Daemon's reason for a refusal, as it says it without its
// prefix, and with a capital.
func reasonOf(err error) string {
	return capitalized(strings.TrimPrefix(cmp.Or(daemonReason(err), err.Error()), "workspaces: "))
}

// saidIn returns what says in line why something failed, and empties the line
// when it did not.
func saidIn(line *ui.Signal[string], failed string) func(err error) {
	return func(err error) {
		if err == nil {
			line.Set("")
			return
		}
		line.Set(problemOf(failed, err))
	}
}
