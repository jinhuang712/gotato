package window

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// The window speaks to the person in their words, never in the runtime's:
// a model by its name, an effort as a word. This file holds those words, and
// words_number.go, words_money.go and words_time.go those of figures.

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

// The words of the live line.
const (
	wordWorking    = "Working"
	wordCompacting = "Compacting"
	wordWaiting    = "Waiting for the provider"
	wordStopping   = "Stopping"
)

// workWord says what a Run does that says nothing else of itself.
func workWord(doing timeline.Activity) string {
	switch doing {
	case timeline.ActivityCompacting:
		return wordCompacting
	case timeline.ActivityWaitingProvider:
		return wordWaiting
	}
	return wordWorking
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

// briefPath is the longest a path is written in full, in characters, and
// briefKeep how many of its last names a longer one keeps.
const (
	briefPath = 48
	briefKeep = 2
)

// brief writes a path in a few words: a short one whole, and of a long one
// only its last names after an ellipsis.
func brief(path string) string {
	if utf8.RuneCountInString(path) <= briefPath {
		return path
	}
	names := strings.Split(path, "/")
	if len(names) <= briefKeep {
		return path
	}
	return "\u2026/" + strings.Join(names[len(names)-briefKeep:], "/")
}

// capitalized is text with its first letter in upper case.
func capitalized(text string) string {
	r, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return text
	}
	return string(unicode.ToUpper(r)) + text[size:]
}

// short writes a path with the home directory as "~".
func (a *App) short(path string) string { return underHome(path, a.cfg.Home) }

// underHome writes a path with the directory home as "~", and any other as it is.
func underHome(path, home string) string {
	if home != "" && (path == home || strings.HasPrefix(path, home+"/")) {
		return "~" + strings.TrimPrefix(path, home)
	}
	return path
}
