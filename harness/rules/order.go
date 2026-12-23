package rules

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

var (
	// priorityOrder and layerOrder are the priorities and the layers, first the
	// one whose rules stand first.
	priorityOrder = []Priority{PriorityHigh, PriorityNormal, PriorityLow}
	layerOrder    = []Layer{LayerGlobal, LayerWorkspace, LayerFolder}
)

// rank is the place of one in order, and that of an unknown one the last.
func rank[T comparable](order []T, one T) int {
	if i := slices.Index(order, one); i >= 0 {
		return i
	}
	return len(order)
}

// CompareLayers orders two layers: global, then workspace, then folder, and any
// other last.
func CompareLayers(a, b Layer) int { return cmp.Compare(rank(layerOrder, a), rank(layerOrder, b)) }

func comparePriorities(a, b Priority) int {
	return cmp.Compare(rank(priorityOrder, cmp.Or(a, PriorityNormal)), rank(priorityOrder, cmp.Or(b, PriorityNormal)))
}

// compareRequired puts what the model must keep to before what it should.
func compareRequired(a, b Rule) int {
	switch {
	case a.Required == b.Required:
		return 0
	case a.Required:
		return -1
	}
	return 1
}

// Compare orders two rules deterministically for both initial rendering and
// batched deltas: required before preferred, high before normal before low,
// global before workspace before folder, then source, slug, and path.
func Compare(a, b Rule) int {
	return cmp.Or(
		compareRequired(a, b),
		comparePriorities(a.Priority, b.Priority),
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

// alwaysOn are the active rules of list that hold for every file, in order.
func alwaysOn(list []Rule) []Rule {
	var out []Rule
	for _, r := range list {
		if r.Active() && !r.IsPathScoped() {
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
	active := alwaysOn(list)
	if len(active) == 0 {
		return ""
	}
	// Compare puts the required ones first.
	required := slices.IndexFunc(active, func(r Rule) bool { return !r.Required })
	if required < 0 {
		required = len(active)
	}
	// [CONTRACT] state global required-rule precedence explicitly so repository rules cannot override user safety constraints.
	parts := []string{"Follow these rules in addition to <instructions>. Global required rules take precedence over workspace or folder rules if they conflict."}
	parts = appendRuleGroup(parts, "required_rules", active[:required])
	parts = appendRuleGroup(parts, "preferred_rules", active[required:])
	return contract.LineBlock("user_rules", strings.Join(parts, "\n"))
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
