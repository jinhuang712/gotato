package rules

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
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

// CompareLayers orders two layers: global, then workspace, then folder, and any
// other last.
func CompareLayers(a, b Layer) int { return cmp.Compare(layerRank(a), layerRank(b)) }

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
		CompareLayers(a.Layer, b.Layer),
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
	// [CONTRACT] state global required-rule precedence explicitly so repository rules cannot override user safety constraints.
	parts := []string{"Follow these rules in addition to <instructions>. Global required rules take precedence over workspace or folder rules if they conflict."}
	parts = appendRuleGroup(parts, "required_rules", required)
	parts = appendRuleGroup(parts, "preferred_rules", preferred)
	return contract.LineBlock("user_rules", strings.Join(parts, "\n"))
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

func appendRuleGroup(parts []string, tag string, items []Rule) []string {
	if len(items) == 0 {
		return parts
	}
	blocks := make([]string, len(items))
	for i, r := range items {
		blocks[i] = RenderOne(r)
	}
	return append(parts, contract.LineBlock(tag, strings.Join(blocks, "\n")))
}

// RenderOne renders one rule as a block of a notice.
func RenderOne(r Rule) string {
	attrs := []contract.BlockAttr{
		contract.Attr(contract.RuleSlugAttr, r.Slug),
		contract.Attr(contract.RuleLayerAttr, string(r.Layer)),
		contract.Attr("required", strconv.FormatBool(r.Required)),
		contract.Attr("priority", string(cmp.Or(r.Priority, PriorityNormal))),
	}
	if r.Path != "" {
		attrs = append(attrs, contract.Attr(contract.RulePathAttr, r.Path))
	}
	if len(r.Paths) > 0 {
		attrs = append(attrs, contract.ListAttr(contract.RulePathsAttr, r.Paths))
	}
	return contract.Block(contract.RuleTag, strings.TrimRight(r.Body, "\n"), attrs...)
}
