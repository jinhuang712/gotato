package window

import (
	"fmt"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The window speaks to the person in their words, never in the runtime's:
// a model by its name, an effort as a word, a time in seconds. This file
// holds those words.

// effortNames are the efforts as the person reads them.
var effortNames = map[string]string{
	"none": "None", "minimal": "Minimal", "low": "Low", "medium": "Medium", "high": "High", "xhigh": "Extra high", "max": "Max",
}

// effortName is an effort as the person reads it. One the window does not
// know is shown as it is.
func effortName(effort string) string {
	if name, ok := effortNames[effort]; ok {
		return name
	}
	return effort
}

// modelName is the name a model shows under: the catalog's, else its ID at
// its provider.
func (a *App) modelName(id string) string {
	if m, ok := a.modelInfo(id); ok && m.Name != "" {
		return m.Name
	}
	if _, name, ok := strings.Cut(id, modelSeparator); ok {
		return name
	}
	return id
}

// modelSeparator parts a provider from a model in a model ID.
const modelSeparator = "/"

// providerIn is the provider's ID in a model ID, and "" for one that names
// none.
func providerIn(model string) string {
	id, _, found := strings.Cut(model, modelSeparator)
	if !found {
		return ""
	}
	return id
}

// modelInfo is the catalog's entry of a model: of its whole ID, or of an ID
// with no provider, as a conversation made before IDs named providers keeps
// it, the first model of that name. A binding that calls it follows the
// catalog.
func (a *App) modelInfo(id string) (contract.ModelInfo, bool) {
	models := a.catalog.Get().Models
	for _, exact := range []bool{true, false} {
		for _, m := range models {
			_, name, _ := strings.Cut(m.ID, modelSeparator)
			if m.ID == id || (!exact && id != "" && name == id) {
				return m, true
			}
		}
	}
	return contract.ModelInfo{}, false
}

// The words of the live line.
const (
	wordWorking    = "Working"
	wordCompacting = "Compacting"
)

// sendWays are the ways to send a message while a Run goes, with the keys
// of each.
var sendWays = []struct{ kind, label, action string }{
	{contract.MessageSteer, "Send at the next step", "send"},
	{contract.MessageFollowUp, "Send when the task ends", "follow_up"},
	{contract.MessageInterrupt, "Interrupt and send", "interrupt"},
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

// timeBase splits a duration into hours, minutes and seconds, and hoursInDay
// the hours into days.
const (
	timeBase   = 60
	hoursInDay = 24
)

// seconds writes a duration as the person reads it: 4s, 12s, 2m 05s, 3h 05m,
// 11d 21h.
// Under a second it writes nothing, because a time that short tells the
// person nothing.
func seconds(d time.Duration) string {
	switch {
	case d < time.Second:
		return ""
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%timeBase)
	case d < hoursInDay*time.Hour:
		return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%timeBase)
	default:
		return fmt.Sprintf("%dd %02dh", int(d.Hours())/hoursInDay, int(d.Hours())%hoursInDay)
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
