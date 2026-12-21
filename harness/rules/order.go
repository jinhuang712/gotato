package rules

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	rankFirst = iota
	rankSecond
	rankThird
	rankFallback
)

func priorityRank(p Priority) int {
	switch p {
	case PriorityHigh:
		return rankFirst
	case PriorityNormal, "":
		return rankSecond
	case PriorityLow:
		return rankThird
	default:
		return rankFallback
	}
}

func layerRank(l Layer) int {
	switch l {
	case LayerGlobal:
		return rankFirst
	case LayerWorkspace:
		return rankSecond
	case LayerFolder:
		return rankThird
	default:
		return rankFallback
	}
}

func requiredRank(r Rule) int {
	if r.Required {
		return rankFirst
	}
	return rankSecond
}

// Compare orders two rules deterministically for both initial rendering and
// batched deltas: required before preferred, high before normal before low,
// global before workspace before folder, then source, slug, and path.
func Compare(a, b Rule) int {
	return cmp.Or(
		cmp.Compare(requiredRank(a), requiredRank(b)),
		cmp.Compare(priorityRank(a.Priority), priorityRank(b.Priority)),
		cmp.Compare(layerRank(a.Layer), layerRank(b.Layer)),
		cmp.Compare(a.Source, b.Source),
		cmp.Compare(a.Slug, b.Slug),
		cmp.Compare(a.Path, b.Path),
		cmp.Compare(a.Key, b.Key),
	)
}

// Sort sorts rules in place with Compare.
func Sort(list []Rule) {
	slices.SortFunc(list, Compare)
}

// AlwaysOn returns the sorted active always-on rules from list.
func AlwaysOn(list []Rule) []Rule {
	var out []Rule
	for _, r := range list {
		if r.Active() && !r.IsPathScoped() {
			out = append(out, r)
		}
	}
	Sort(out)
	return out
}

// PathScoped returns the sorted active path-scoped rules from list.
func PathScoped(list []Rule) []Rule {
	var out []Rule
	for _, r := range list {
		if r.Active() && r.IsPathScoped() {
			out = append(out, r)
		}
	}
	Sort(out)
	return out
}

// RenderAlwaysOn renders the active always-on rules into a deterministic
// <user_rules> block grouped by required vs preferred. Returns "" when there
// are no active always-on rules so workspaces without atomic rules stay
// byte-identical.
func RenderAlwaysOn(list []Rule) string {
	active := AlwaysOn(list)
	if len(active) == 0 {
		return ""
	}
	required, preferred := partitionRequired(active)
	var b strings.Builder
	b.WriteString("<user_rules>\n")
	// [CONTRACT] state global required-rule precedence explicitly so repository rules cannot override user safety constraints.
	b.WriteString("Follow these rules in addition to <instructions>. Global required rules take precedence over workspace or folder rules if they conflict.")
	appendRuleGroup(&b, "required_rules", required)
	appendRuleGroup(&b, "preferred_rules", preferred)
	b.WriteString("\n</user_rules>")
	return b.String()
}

func partitionRequired(active []Rule) (required, preferred []Rule) {
	for _, r := range active {
		if r.Required {
			required = append(required, r)
		} else {
			preferred = append(preferred, r)
		}
	}
	return required, preferred
}

func appendRuleGroup(b *strings.Builder, tag string, items []Rule) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(b, "\n<%s>\n", tag)
	for i, r := range items {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(RenderOne(r))
	}
	fmt.Fprintf(b, "\n</%s>", tag)
}

// RenderOne renders a single rule into a tagged <rule ...> block.
func RenderOne(r Rule) string {
	p := r.Priority
	if p == "" {
		p = PriorityNormal
	}
	var attrs strings.Builder
	fmt.Fprintf(&attrs, ` id="%s" layer="%s" required="%s" priority="%s"`,
		escapeAttr(r.Slug), escapeAttr(string(r.Layer)), strconv.FormatBool(r.Required), escapeAttr(string(p)))
	if r.Path != "" {
		fmt.Fprintf(&attrs, ` path="%s"`, escapeAttr(r.Path))
	}
	if len(r.Paths) > 0 {
		fmt.Fprintf(&attrs, ` paths="%s"`, escapeAttr(strings.Join(r.Paths, ",")))
	}
	body := strings.TrimRight(r.Body, "\n")
	if strings.Contains(body, "\n") {
		return fmt.Sprintf("<rule%s>\n%s\n</rule>", attrs.String(), body)
	}
	return fmt.Sprintf("<rule%s>%s</rule>", attrs.String(), body)
}

func escapeAttr(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '&':
			b.WriteString("&amp;")
		case r == '"':
			b.WriteString("&quot;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case unicode.IsControl(r):
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
