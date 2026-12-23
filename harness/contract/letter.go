package contract

import (
	"net/url"
	"strings"
)

// The kinds of the letters: the notices that tell a model of a Session what its
// person did not say. A Client shows no Item for one.
const (
	// LetterToolsOffered gives a model the tools it runs with call.
	LetterToolsOffered = "tools_offered"
	// LetterWorkspaceContext carries a Session's workspace binding, rules,
	// folder instructions and skill catalog. A Client shows the rules and the
	// place it gives, and not its text.
	LetterWorkspaceContext = "workspace_context"
	// LetterRulesChanged says a rule was added, changed or removed. A Client
	// shows the rules, and not the letter.
	LetterRulesChanged = "rules_changed"
	// LetterRulesActivated gives the rules for the files a Tool call touched,
	// which a Client shows likewise.
	LetterRulesActivated = "rules_activated"
)

// The lines that name the rules of a letter by their keys.
const (
	activatedOpen, activatedClose = `<activated_rules keys="`, `">`
	removedOpen, removedClose     = `<removed_rules keys="`, `" />`
)

// ActivatedRules is the first line of a letter of the kind
// LetterRulesActivated, which names the rules it gives by their keys.
func ActivatedRules(keys []string) string {
	return activatedOpen + joinKeys(keys) + activatedClose
}

// ActivatedRuleKeys returns the keys of the rules that text, a letter of the
// kind LetterRulesActivated, gives.
func ActivatedRuleKeys(text string) []string {
	// [SECURITY] only the line before any path or rule is read, so neither can name a key.
	line, _, _ := strings.Cut(text, "\n")
	return splitKeys(line, activatedOpen, activatedClose)
}

// RemovedRules is the second line of a letter of the kind LetterRulesChanged
// that removes rules, which it names by their keys.
func RemovedRules(keys []string) string {
	return removedOpen + joinKeys(keys) + removedClose
}

// RemovedRuleKeys returns the keys of the rules that text, a letter of the
// kind LetterRulesChanged, removes.
func RemovedRuleKeys(text string) []string {
	// [SECURITY] only the line before any rule is read, so the text of a rule cannot remove another.
	_, rest, _ := strings.Cut(text, "\n")
	line, _, _ := strings.Cut(rest, "\n")
	return splitKeys(line, removedOpen, removedClose)
}

func joinKeys(keys []string) string {
	parts := make([]string, len(keys))
	for i, key := range keys {
		parts[i] = url.QueryEscape(key)
	}
	return strings.Join(parts, ",")
}

func splitKeys(line, before, after string) []string {
	raw, opens := strings.CutPrefix(line, before)
	raw, closes := strings.CutSuffix(raw, after)
	if !opens || !closes || raw == "" {
		return nil
	}
	var keys []string
	for part := range strings.SplitSeq(raw, ",") {
		if key, err := url.QueryUnescape(part); err == nil && key != "" {
			keys = append(keys, key)
		}
	}
	return keys
}
