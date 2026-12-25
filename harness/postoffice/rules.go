package postoffice

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/harness/wording"
)

// InstructionsChange is what happened to one file of instructions, such as an
// AGENTS.md. Layer and Content are what it is now, and empty for one that was
// removed.
type InstructionsChange struct {
	Path    string
	Kind    ChangeKind
	Layer   rules.Layer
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
	said wording.Text
	// block gives the rule as it is now, and is empty for a removal.
	block wording.Text
	// gone ends a removal told in a list, and goneAlone is the sentence that ends
	// one told alone.
	gone, goneAlone string
}

// alone is the one change a notice tells of.
func (s ruleSentence) alone() wording.Text {
	end := " " + s.goneAlone
	if len(s.block) > 0 {
		end = "\n"
	}
	return wording.Join("", s.said, wording.Plain(" during this conversation. "+earlierRulesText+end), s.block)
}

// listed is the change as a line of a list, with its block after it.
func (s ruleSentence) listed() wording.Text {
	end := s.gone
	if len(s.block) > 0 {
		end = ":\n"
	}
	return wording.Join("", wording.Plain("- "), s.said, wording.Plain(end), s.block)
}

// RulesChanged builds the letter that tells the model of the Run about to start
// what happened to its rules since the Session's last Run began. It carries the
// new text of each, so the top-level system prefix never has to be rewritten,
// and holds any number of changes, so the runtime's queue of notices never
// overflows. It reports false when nothing changed.
func RulesChanged(sessionID string, files []InstructionsChange, changed []RuleChange) (Letter, bool) {
	sentences := make([]ruleSentence, 0, len(files)+len(changed))
	for _, f := range orderFiles(files) {
		sentences = append(sentences, instructionsSentence(f))
	}
	for _, r := range orderRules(changed) {
		sentences = append(sentences, oneRuleSentence(r))
	}
	letter := Letter{SessionID: sessionID, Kind: LetterRulesChanged}
	switch len(sentences) {
	case 0:
		return Letter{}, false
	case 1:
		letter.Text = sentences[0].alone()
	default:
		lines := []wording.Text{wording.Plain(manyRulesText)}
		for _, s := range sentences {
			lines = append(lines, s.listed())
		}
		letter.Text = wording.Join("\n", lines...)
	}
	return letter, true
}

func instructionsSentence(f InstructionsChange) ruleSentence {
	said := "The rules in " + wording.Inline(f.Path) + " were " + string(f.Kind)
	if f.Kind == ChangeRemoved {
		return ruleSentence{said: tellGone(f.Path, said), gone: " and no longer apply.", goneAlone: "Those rules no longer apply."}
	}
	return ruleSentence{said: wording.Plain(said), block: rules.RenderInstructions(f.Layer, f.Path, f.Content)}
}

func oneRuleSentence(r RuleChange) ruleSentence {
	said := "The rule " + ruleLabel(r) + " was " + string(r.Kind)
	if r.Kind == ChangeRemoved {
		return ruleSentence{said: tellGone(r.Key, said), gone: " and no longer applies.", goneAlone: "That rule no longer applies."}
	}
	return ruleSentence{said: wording.Plain(said), block: rules.RenderOne(r.Rule)}
}

// tellGone is the words that tell the rule or the file of instructions key is
// there no more.
func tellGone(key, words string) wording.Text {
	return wording.Tell(wording.Fact{Rule: &wording.Rule{Key: key, Gone: true}}, words)
}

// ruleLabel names a rule by its slug, its layer and its file, or by what its key
// says of one that is there no more.
func ruleLabel(r RuleChange) string {
	slug, layer := r.Rule.Slug, string(r.Rule.Layer)
	if slug == "" {
		name, ok := contract.ParseRuleKey(r.Key)
		if !ok {
			return wording.Inline(r.Key)
		}
		slug, layer = name.Slug, name.Layer
	}
	where := layer
	if r.Rule.Path != "" {
		where += ", " + r.Rule.Path
	}
	return wording.Inline(fmt.Sprintf("%s (%s)", slug, where))
}

func orderFiles(files []InstructionsChange) []InstructionsChange {
	return slices.SortedFunc(slices.Values(files), func(a, b InstructionsChange) int { return cmp.Compare(a.Path, b.Path) })
}

// orderRules is changed with the rules that hold first, in the order of the
// rules, and then those that were removed, by their keys.
func orderRules(changed []RuleChange) []RuleChange {
	return slices.SortedFunc(slices.Values(changed), func(a, b RuleChange) int {
		goneA, goneB := a.Kind == ChangeRemoved, b.Kind == ChangeRemoved
		switch {
		case goneA && goneB:
			return cmp.Compare(a.Key, b.Key)
		case goneA:
			return 1
		case goneB:
			return -1
		}
		return cmp.Or(rules.Compare(a.Rule, b.Rule), cmp.Compare(a.Key, b.Key))
	})
}

// RulesActivated builds the append-only notice that gives the rules for some
// files, matched, which hold for the files at paths that recent tool calls
// touched.
func RulesActivated(sessionID string, paths []string, matched []rules.Rule) Letter {
	ordered := slices.Clone(matched)
	rules.Sort(ordered)
	shown := make([]string, len(paths))
	for i, path := range paths {
		shown[i] = wording.Inline(path)
	}
	lines := []wording.Text{wording.Plain("Path-scoped rules activated for " + strings.Join(shown, ", ") + ":")}
	for _, r := range ordered {
		lines = append(lines, rules.RenderOne(r))
	}
	return Letter{SessionID: sessionID, Kind: LetterRulesActivated, Text: wording.Join("\n", lines...)}
}
