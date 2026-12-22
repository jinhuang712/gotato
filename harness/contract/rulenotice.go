package contract

import (
	"net/url"
	"strings"
)

// The kinds of the notices that give a model the rules a Session works under
// and take them back. A Client shows the rules, and not the notices.
const (
	// NoticeRulesChanged says a rule was added, changed or removed.
	NoticeRulesChanged = "rules_changed"
	// NoticeRulesActivated gives the rules for the files a Tool call touched.
	NoticeRulesActivated = "rules_activated"
)

// The lines that name the rules of a notice by their keys.
const (
	activatedOpen, activatedClose = `<activated_rules keys="`, `">`
	removedOpen, removedClose     = `<removed_rules keys="`, `" />`
)

// ActivatedRules is the first line of a notice of the kind
// NoticeRulesActivated, which names the rules it gives by their keys.
func ActivatedRules(keys []string) string {
	return activatedOpen + joinKeys(keys) + activatedClose
}

// ActivatedRuleKeys returns the keys of the rules that text, a notice of the
// kind NoticeRulesActivated, gives.
func ActivatedRuleKeys(text string) []string {
	// [SECURITY] only the line before any path or rule is read, so neither can name a key.
	line, _, _ := strings.Cut(text, "\n")
	return splitKeys(line, activatedOpen, activatedClose)
}

// RemovedRules is the second line of a notice of the kind NoticeRulesChanged
// that removes rules, which it names by their keys.
func RemovedRules(keys []string) string {
	return removedOpen + joinKeys(keys) + removedClose
}

// RemovedRuleKeys returns the keys of the rules that text, a notice of the
// kind NoticeRulesChanged, removes.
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
