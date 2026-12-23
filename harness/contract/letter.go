package contract

import (
	"net/url"
	"regexp"
	"strings"
)

// The kinds of the letters: the letters that tell a model of a Session what its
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
	activatedTag                  = "activated_rules"
	activatedOpen, activatedClose = `<` + activatedTag + ` keys="`, `">`
	removedOpen, removedClose     = `<removed_rules keys="`, `" />`
)

// ActivatedRules is the text of a letter of the kind LetterRulesActivated that
// gives the rules in body. Its first line names them by their keys.
func ActivatedRules(keys []string, body string) string {
	return activatedOpen + joinKeys(keys) + activatedClose + "\n" + body + "\n" + closeTag(activatedTag)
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

// The sentences that say what happened to a file of instructions.
const (
	instructionsLead    = "The rules in "
	instructionsRemoved = " were removed"
	// DuringConversation ends the sentence of a change told alone.
	DuringConversation = " during this conversation."
	// InstructionsGone ends the line of a removed file in a list of changes.
	InstructionsGone = " and no longer apply."
)

// InstructionsChanged begins the sentence of a letter of the kind
// LetterRulesChanged that says what happened to the file of instructions at
// path: change is "added", "changed" or "removed".
func InstructionsChanged(path, change string) string {
	return instructionsLead + Inline(path) + " were " + change
}

// removedFile is the line that says a file of instructions was removed, alone
// in its notice or in a list.
var removedFile = regexp.MustCompile(`^(?:` + instructionsLead + `(.+)` + instructionsRemoved + regexp.QuoteMeta(DuringConversation) + `.*|- ` +
	instructionsLead + `(.+)` + instructionsRemoved + regexp.QuoteMeta(InstructionsGone) + `)$`)

// RemovedInstructions returns the paths of the files of instructions that lines,
// those of a letter of the kind LetterRulesChanged outside its blocks, say were
// removed.
func RemovedInstructions(lines []string) []string {
	var paths []string
	for _, line := range lines {
		if m := removedFile.FindStringSubmatch(line); m != nil {
			paths = append(paths, ReadInline(m[1]+m[2]))
		}
	}
	return paths
}

const keySeparator = ":"

// RuleKey is the identity of a rule across layers and folders: the layer it
// comes from, the folder or the store that holds it, and its name.
func RuleKey(layer, source, slug string) string {
	return layer + keySeparator + source + keySeparator + slug
}

// RuleName is what a key says of its rule.
type RuleName struct{ Layer, Source, Slug string }

// ParseRuleKey reads a key that RuleKey wrote, and is false for any other text. A
// source may hold the separator, and a layer and a slug do not.
func ParseRuleKey(key string) (RuleName, bool) {
	layer, rest, _ := strings.Cut(key, keySeparator)
	source, slug, ok := strings.CutLast(rest, keySeparator)
	return RuleName{Layer: layer, Source: source, Slug: slug}, ok && slug != ""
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
