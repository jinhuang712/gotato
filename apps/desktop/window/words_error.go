package window

import (
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/client"
)

// This file writes what failed as the person reads it: what could not be
// done, and the Daemon's reason.

// problemOf is a failure in the person's words: what could not be done,
// and the Daemon's reason when it gave one, or that there is no Daemon.
func problemOf(failed string, err error) string {
	if errors.Is(err, errNoDaemon) {
		return withReason(failed, err.Error())
	}
	var e *client.Error
	if !errors.As(err, &e) || e.Message == "" {
		return sentence(failed)
	}
	return withReason(failed, e.Message)
}

// sentence is a text that ends as a sentence does.
func sentence(text string) string {
	if text == "" || strings.ContainsAny(text[len(text)-1:], ".!?") || strings.HasSuffix(text, "…") {
		return text
	}
	return text + "."
}

// withReason is what could not be done with the last part of the Daemon's
// message, which is its reason.
func withReason(failed, reason string) string {
	if i := strings.LastIndex(reason, ": "); i >= 0 {
		reason = reason[i+2:]
	}
	return sentence(failed + ": " + reason)
}

// reasonOf is the Daemon's reason for a refusal, as it says it without its
// prefix, and with a capital.
func reasonOf(err error) string {
	text := err.Error()
	var e *client.Error
	if errors.As(err, &e) && e.Message != "" {
		text = e.Message
	}
	return capitalized(strings.TrimPrefix(text, "workspaces: "))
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
