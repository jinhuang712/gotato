package postoffice

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/jinhuang712/gotato/harness/rules"
)

const (
	activatedTagPrefix = `<activated_rules keys="`
	removedTagPrefix   = `<removed_rules keys="`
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
		if ch.Key != "" {
			text += "\n" + removedKeysLine([]string{ch.Key})
		}
	} else {
		text += "\n" + rules.RenderOne(ch.Rule)
	}
	return Letter{SessionID: sessionID, Kind: NoticeRulesChanged, Text: text}
}

// RulesBatchChanged combines multiple instruction or atomic rule changes into
// one deterministically ordered rules_changed letter so large edits or scope
// transitions never exceed the runtime's pending notice queue limit.
func RulesBatchChanged(sessionID string, files []FileRuleChange, atomic []AtomicRuleChange) Letter {
	sortedAtomic := sortedAtomicChanges(atomic)
	var b strings.Builder
	b.WriteString("Multiple rules were updated during this conversation. The replies above were given the earlier rules, which said something else.")
	if removed := removedAtomicKeys(sortedAtomic); len(removed) > 0 {
		b.WriteByte('\n')
		b.WriteString(removedKeysLine(removed))
	}
	for _, f := range sortedFileChanges(files) {
		appendFileRuleChange(&b, f)
	}
	for _, a := range sortedAtomic {
		appendAtomicRuleChange(&b, a)
	}
	return Letter{SessionID: sessionID, Kind: NoticeRulesChanged, Text: b.String()}
}

func appendFileRuleChange(b *strings.Builder, f FileRuleChange) {
	switch {
	case f.Change == Removed:
		fmt.Fprintf(b, "\n- The rules in %s were removed and no longer apply.", f.Path)
	case f.Content != "":
		fmt.Fprintf(b, "\n- The rules in %s were %s:\n<instructions path=%q>\n%s\n</instructions>", f.Path, f.Change, f.Path, f.Content)
	default:
		fmt.Fprintf(b, "\n- The rules in %s were %s.", f.Path, f.Change)
	}
}

func appendAtomicRuleChange(b *strings.Builder, a AtomicRuleChange) {
	label := atomicRuleLabel(a)
	if a.Change == Removed {
		fmt.Fprintf(b, "\n- The rule %s was removed and no longer applies.", label)
		return
	}
	fmt.Fprintf(b, "\n- The rule %s was %s:\n%s", label, a.Change, rules.RenderOne(a.Rule))
}

// RulesActivated builds the append-only notice injecting newly matched
// path-scoped atomic rules triggered by the files recent tool calls touched.
func RulesActivated(sessionID string, paths []string, matched []rules.Rule) Letter {
	ordered := slices.Clone(matched)
	rules.Sort(ordered)
	keys := make([]string, 0, len(ordered))
	for _, r := range ordered {
		if r.Key != "" {
			keys = append(keys, r.Key)
		}
	}
	safePaths := make([]string, len(paths))
	for i, p := range paths {
		safePaths[i] = sanitizeInlineDisplay(p)
	}
	var b strings.Builder
	// [SECURITY] emit the trusted machine-readable key header on line 1 before any filesystem paths or rule bodies.
	fmt.Fprintf(&b, "%s%s\">\n", activatedTagPrefix, encodeKeys(keys))
	fmt.Fprintf(&b, "Path-scoped rules activated for %s:", strings.Join(safePaths, ", "))
	for _, r := range ordered {
		b.WriteByte('\n')
		b.WriteString(rules.RenderOne(r))
	}
	b.WriteString("\n</activated_rules>")
	return Letter{SessionID: sessionID, Kind: NoticeRulesActivated, Text: b.String()}
}

// ActivatedRuleKeys returns the canonical rule keys recorded in the trusted
// first header line of a rules_activated notice.
func ActivatedRuleKeys(text string) []string {
	line, _, _ := strings.Cut(text, "\n")
	return decodeTagLineKeys(line, activatedTagPrefix, `">`)
}

// RemovedRuleKeys returns the canonical rule keys recorded in the trusted
// header line of a rules_changed notice. It inspects only the header line
// before rule bodies so rule content cannot spoof removals.
func RemovedRuleKeys(text string) []string {
	return decodeSecondLineKeys(text, removedTagPrefix, `" />`)
}

func removedAtomicKeys(sorted []AtomicRuleChange) []string {
	var keys []string
	for _, a := range sorted {
		if a.Change == Removed && a.Key != "" {
			keys = append(keys, a.Key)
		}
	}
	return keys
}

func removedKeysLine(keys []string) string {
	return fmt.Sprintf(`%s%s" />`, removedTagPrefix, encodeKeys(keys))
}

func encodeKeys(keys []string) string {
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = url.QueryEscape(k)
	}
	return strings.Join(parts, ",")
}

func decodeSecondLineKeys(text, prefix, suffix string) []string {
	// [SECURITY] inspect only line 2 (the harness header before any rule body) so rule text cannot forge removal keys.
	_, rest, ok := strings.Cut(text, "\n")
	if !ok {
		return nil
	}
	line, _, _ := strings.Cut(rest, "\n")
	return decodeTagLineKeys(line, prefix, suffix)
}

func decodeTagLineKeys(line, prefix, suffix string) []string {
	if !strings.HasPrefix(line, prefix) || !strings.HasSuffix(line, suffix) {
		return nil
	}
	raw := line[len(prefix) : len(line)-len(suffix)]
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if key, err := url.QueryUnescape(p); err == nil && key != "" {
			out = append(out, key)
		}
	}
	return out
}

func sanitizeInlineDisplay(s string) string {
	for _, r := range s {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return strconv.Quote(s)
		}
	}
	return s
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
			return fmt.Sprintf("%s (%s, %s)", sanitizeInlineDisplay(ch.Rule.Slug), ch.Rule.Layer, sanitizeInlineDisplay(ch.Rule.Path))
		}
		return fmt.Sprintf("%s (%s)", sanitizeInlineDisplay(ch.Rule.Slug), ch.Rule.Layer)
	}
	// Key format is "<layer>:<source>:<slug>".
	if layer, rest, ok := strings.Cut(ch.Key, ":"); ok {
		if idx := strings.LastIndex(rest, ":"); idx >= 0 && idx+1 < len(rest) {
			slug := rest[idx+1:]
			return fmt.Sprintf("%s (%s)", sanitizeInlineDisplay(slug), layer)
		}
	}
	return sanitizeInlineDisplay(ch.Key)
}
