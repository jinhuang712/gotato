package postoffice

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/rules"
)

// FileRuleChange describes one AGENTS.md / CLAUDE.md rule file change.
type FileRuleChange struct {
	Path    string
	Change  Change
	Content string
}

// AtomicRuleChange describes one Gotato atomic rule change.
type AtomicRuleChange struct {
	Key    string
	Change Change
	Rule   rules.Rule
}

// AtomicRuleChanged builds a rules_changed letter for one Gotato atomic rule
// that was added, changed, or removed between Runs.
func AtomicRuleChanged(sessionID string, ch AtomicRuleChange) Letter {
	label := atomicRuleLabel(ch)
	text := "The rule " + label + " was " + string(ch.Change) + " during this conversation. The replies above were given the earlier rules, which said something else."
	if ch.Change == Removed {
		text += " That rule no longer applies."
	} else {
		text += "\n" + rules.RenderOne(ch.Rule)
	}
	return Letter{SessionID: sessionID, Kind: NoticeRulesChanged, Text: text}
}

// RulesBatchChanged combines multiple instruction or atomic rule changes into
// one deterministically ordered rules_changed letter so large edits or scope
// transitions never exceed the runtime's pending notice queue limit.
func RulesBatchChanged(sessionID string, files []FileRuleChange, atomic []AtomicRuleChange) Letter {
	var b strings.Builder
	b.WriteString("Multiple rules were updated during this conversation. The replies above were given the earlier rules, which said something else.")
	for _, f := range sortedFileChanges(files) {
		switch {
		case f.Change == Removed:
			fmt.Fprintf(&b, "\n- The rules in %s were removed and no longer apply.", f.Path)
		case f.Content != "":
			fmt.Fprintf(&b, "\n- The rules in %s were %s:\n<instructions path=%q>\n%s\n</instructions>", f.Path, f.Change, f.Path, f.Content)
		default:
			fmt.Fprintf(&b, "\n- The rules in %s were %s.", f.Path, f.Change)
		}
	}
	for _, a := range sortedAtomicChanges(atomic) {
		label := atomicRuleLabel(a)
		if a.Change == Removed {
			fmt.Fprintf(&b, "\n- The rule %s was removed and no longer applies.", label)
			continue
		}
		fmt.Fprintf(&b, "\n- The rule %s was %s:\n%s", label, a.Change, rules.RenderOne(a.Rule))
	}
	return Letter{SessionID: sessionID, Kind: NoticeRulesChanged, Text: b.String()}
}

// RuleChangeLetters returns the minimal deterministic rules_changed letters for
// files and atomic rule changes: a single change keeps its dedicated wording,
// while two or more changes batch into one letter to stay well within queue caps.
func RuleChangeLetters(sessionID string, files []FileRuleChange, atomic []AtomicRuleChange) []Letter {
	total := len(files) + len(atomic)
	switch {
	case total == 0:
		return nil
	case len(files) == 1 && len(atomic) == 0:
		f := files[0]
		return []Letter{RulesChanged(sessionID, f.Path, f.Change, f.Content)}
	case len(files) == 0 && len(atomic) == 1:
		return []Letter{AtomicRuleChanged(sessionID, atomic[0])}
	default:
		return []Letter{RulesBatchChanged(sessionID, files, atomic)}
	}
}

func sortedFileChanges(in []FileRuleChange) []FileRuleChange {
	out := slices.Clone(in)
	slices.SortFunc(out, func(a, b FileRuleChange) int {
		return strings.Compare(a.Path, b.Path)
	})
	return out
}

func sortedAtomicChanges(in []AtomicRuleChange) []AtomicRuleChange {
	out := slices.Clone(in)
	slices.SortFunc(out, func(a, b AtomicRuleChange) int {
		aRemoved, bRemoved := a.Change == Removed, b.Change == Removed
		if aRemoved != bRemoved {
			if aRemoved {
				return 1
			}
			return -1
		}
		if aRemoved {
			return strings.Compare(a.Key, b.Key)
		}
		if c := rules.Compare(a.Rule, b.Rule); c != 0 {
			return c
		}
		return strings.Compare(a.Key, b.Key)
	})
	return out
}

func atomicRuleLabel(ch AtomicRuleChange) string {
	if ch.Rule.Slug != "" {
		if ch.Rule.Path != "" {
			return fmt.Sprintf("%s (%s, %s)", ch.Rule.Slug, ch.Rule.Layer, ch.Rule.Path)
		}
		return fmt.Sprintf("%s (%s)", ch.Rule.Slug, ch.Rule.Layer)
	}
	// Key format is "<layer>:<source>:<slug>".
	if layer, rest, ok := strings.Cut(ch.Key, ":"); ok {
		if idx := strings.LastIndex(rest, ":"); idx >= 0 && idx+1 < len(rest) {
			slug := rest[idx+1:]
			return fmt.Sprintf("%s (%s)", slug, layer)
		}
	}
	return ch.Key
}
