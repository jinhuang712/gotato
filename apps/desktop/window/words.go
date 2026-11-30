package window

import (
	"fmt"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
)

// The window speaks to the person in their words, never in the runtime's:
// a model by its name, an effort as a word, a time in seconds. This file
// holds those words.

// effortNames are the efforts as the person reads them.
var effortNames = map[string]string{
	"low": "Low", "medium": "Medium", "high": "High", "xhigh": "Extra high", "max": "Max",
}

// effortName is an effort as the person reads it. One the window does not
// know is shown as it is.
func effortName(effort string) string {
	if name, ok := effortNames[effort]; ok {
		return name
	}
	return effort
}

// modelName is the name a model shows under: the catalog's, else its ID.
func (a *App) modelName(id string) string {
	for _, m := range a.catalog.Models {
		if m.ID == id && m.Name != "" {
			return m.Name
		}
	}
	return id
}

// sendWays are the ways to send a message while a Run goes, with the keys
// of each.
var sendWays = []struct{ kind, label, keys string }{
	{contract.MessageSteer, "Send at the next step", "↩"},
	{contract.MessageFollowUp, "Send when the task ends", "⌘↩"},
	{contract.MessageInterrupt, "Interrupt and send", "⌥."},
}

// queueNote says when a queued message is taken, for the ones that are not
// taken at the next step.
func queueNote(source string) string {
	switch source {
	case contract.MessageFollowUp:
		return "when the task ends"
	case contract.MessageInterrupt:
		return "interrupts"
	default:
		return ""
	}
}

// The counts a number of tokens is written in past them.
const (
	thousand = 1000
	million  = 1000 * thousand
)

// thousands writes a count of tokens in a few characters: 820, 4.1k, 38k,
// 1M.
func thousands(n int) string {
	switch {
	case n < thousand:
		return fmt.Sprintf("%d", n)
	case n < 10*thousand:
		return fmt.Sprintf("%.1fk", float64(n)/thousand)
	case n < million:
		return fmt.Sprintf("%dk", n/thousand)
	case n%million == 0:
		return fmt.Sprintf("%dM", n/million)
	default:
		return fmt.Sprintf("%.1fM", float64(n)/million)
	}
}

// secondsPerMinute splits a duration into minutes and seconds.
const secondsPerMinute = 60

// seconds writes a duration as the person reads it: 4s, 12s, 2m 05s. Under
// a second it writes nothing, because a time that short tells the person
// nothing.
func seconds(d time.Duration) string {
	switch {
	case d < time.Second:
		return ""
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	default:
		return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%secondsPerMinute)
	}
}

// briefPath is the longest a path is written in full, in characters, and
// briefKeep how many of its last names a longer one keeps.
const (
	briefPath = 48
	briefKeep = 2
)

// brief writes a path in a few words: a short one whole, and of a long one
// only its last names after an ellipsis.
func brief(path string) string {
	if len(path) <= briefPath {
		return path
	}
	names := strings.Split(path, "/")
	if len(names) <= briefKeep {
		return path
	}
	return "\u2026/" + strings.Join(names[len(names)-briefKeep:], "/")
}
