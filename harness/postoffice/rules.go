package postoffice

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/rules"
)

// InstructionsChange is what happened to one file of instructions, such as an
// AGENTS.md. Content is what it says now, empty when that is not known.
type InstructionsChange struct {
	Path    string
	Kind    ChangeKind
	Content string
}

// RuleChange is what happened to one rule. Rule may be empty for one that was
// removed.
type RuleChange struct {
	Key  string
	Kind ChangeKind
	Rule rules.Rule
}

// The sentences of a notice of changed rules.
const (
	earlierRulesText = "The replies above were given the earlier rules, which said something else."
	manyRulesText    = "Multiple rules were updated during this conversation. " + earlierRulesText
)

// ruleSentence is one change of a rule or a file of instructions in the words of
// a notice.
type ruleSentence struct {
	// said is what happened, as "The rule x was changed".
	said string
	// gone ends a removal told in a list, and goneAlone is the sentence that ends
	// one told alone. Both are empty for any other change.
	gone, goneAlone string
	// block gives the rule as it is now, and may be empty.
	block string
}

// alone is the sentence of the one change a notice tells of.
func (s ruleSentence) alone() string {
	text := s.said + contract.DuringConversation + " " + earlierRulesText
	if s.goneAlone != "" {
		text += " " + s.goneAlone
	}
	return text
}

// listed is the change as a line of a list, with its block after it.
func (s ruleSentence) listed() string {
	switch {
	case s.gone != "":
		return "- " + s.said + s.gone
	case s.block == "":
		return "- " + s.said + "."
	}
	return "- " + s.said + ":\n" + s.block
}

// RulesChanged builds the letter that tells the model of the Run about to start
// what happened to its rules since the Session's last Run began. It carries the
// new text of each, so the top-level system prefix never has to be rewritten,
// and holds any number of changes, so the runtime's queue of notices never
// overflows. It reports false when nothing changed.
func RulesChanged(sessionID string, files []InstructionsChange, changed []RuleChange) (Letter, bool) {
	now, removedKeys := orderRules(changed)
	sentences := make([]ruleSentence, 0, len(files)+len(now))
	for _, f := range orderFiles(files) {
		sentences = append(sentences, instructionsSentence(f))
	}
	for _, r := range now {
		sentences = append(sentences, oneRuleSentence(r))
	}
	if len(sentences) == 0 {
		return Letter{}, false
	}
	parts := []string{manyRulesText}
	if len(sentences) == 1 {
		parts[0] = sentences[0].alone()
	}
	// [SECURITY] the keys of the removed rules stand before the text of any rule, so no text can name one.
	if len(removedKeys) > 0 {
		parts = append(parts, contract.RemovedRules(removedKeys))
	}
	if len(sentences) == 1 && sentences[0].block != "" {
		parts = append(parts, sentences[0].block)
	}
	if len(sentences) > 1 {
		for _, s := range sentences {
			parts = append(parts, s.listed())
		}
	}
	return Letter{SessionID: sessionID, Kind: NoticeRulesChanged, Text: strings.Join(parts, "\n")}, true
}

func instructionsSentence(f InstructionsChange) ruleSentence {
	s := ruleSentence{said: contract.InstructionsChanged(f.Path, string(f.Kind))}
	switch {
	case f.Kind == ChangeRemoved:
		s.gone, s.goneAlone = contract.InstructionsGone, "Those rules no longer apply."
	case f.Content != "":
		s.block = contract.LineBlock(contract.InstructionsTag, f.Content, contract.Attr(contract.RulePathAttr, f.Path))
	}
	return s
}

func oneRuleSentence(r RuleChange) ruleSentence {
	s := ruleSentence{said: "The rule " + ruleLabel(r) + " was " + string(r.Kind)}
	if r.Kind == ChangeRemoved {
		s.gone, s.goneAlone = " and no longer applies.", "That rule no longer applies."
	} else {
		s.block = rules.RenderOne(r.Rule)
	}
	return s
}

// ruleLabel names a rule by its slug, its layer and its file, or by what its key
// says of one that is there no more.
func ruleLabel(r RuleChange) string {
	slug, layer := r.Rule.Slug, string(r.Rule.Layer)
	if slug == "" {
		name, ok := contract.ParseRuleKey(r.Key)
		if !ok {
			return contract.Inline(r.Key)
		}
		slug, layer = name.Slug, name.Layer
	}
	where := layer
	if r.Rule.Path != "" {
		where += ", " + r.Rule.Path
	}
	return contract.Inline(fmt.Sprintf("%s (%s)", slug, where))
}

func orderFiles(files []InstructionsChange) []InstructionsChange {
	return slices.SortedFunc(slices.Values(files), func(a, b InstructionsChange) int { return cmp.Compare(a.Path, b.Path) })
}

// orderRules is changed with the rules that hold first, in the order of the
// rules, and then those that were removed, by their keys, which it returns too.
func orderRules(changed []RuleChange) (ordered []RuleChange, removedKeys []string) {
	var removed []RuleChange
	for _, r := range changed {
		if r.Kind == ChangeRemoved {
			removed = append(removed, r)
		} else {
			ordered = append(ordered, r)
		}
	}
	slices.SortFunc(ordered, func(a, b RuleChange) int {
		return cmp.Or(rules.Compare(a.Rule, b.Rule), cmp.Compare(a.Key, b.Key))
	})
	slices.SortFunc(removed, func(a, b RuleChange) int { return cmp.Compare(a.Key, b.Key) })
	for _, r := range removed {
		if r.Key != "" {
			removedKeys = append(removedKeys, r.Key)
		}
	}
	return append(ordered, removed...), removedKeys
}

// RulesActivated builds the append-only notice that gives the rules for some
// files, matched, which hold for the files at paths that recent tool calls
// touched.
func RulesActivated(sessionID string, paths []string, matched []rules.Rule) Letter {
	ordered := slices.Clone(matched)
	rules.Sort(ordered)
	shown := make([]string, len(paths))
	for i, path := range paths {
		shown[i] = contract.Inline(path)
	}
	lines := []string{"Path-scoped rules activated for " + strings.Join(shown, ", ") + ":"}
	var keys []string
	for _, r := range ordered {
		if r.Key != "" {
			keys = append(keys, r.Key)
		}
		lines = append(lines, rules.RenderOne(r))
	}
	return Letter{SessionID: sessionID, Kind: NoticeRulesActivated, Text: contract.ActivatedRules(keys, strings.Join(lines, "\n"))}
}
