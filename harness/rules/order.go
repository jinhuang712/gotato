package rules

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/harness/wording"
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
// <user_rules> block grouped by required vs preferred. Returns none when there
// are no active always-on rules so workspaces without atomic rules stay
// byte-identical.
func RenderAlwaysOn(list []Rule) wording.Text {
	active := alwaysOn(list)
	if len(active) == 0 {
		return nil
	}
	// Compare puts the required ones first.
	required := slices.IndexFunc(active, func(r Rule) bool { return !r.Required })
	if required < 0 {
		required = len(active)
	}
	// [CONTRACT] state global required-rule precedence explicitly so repository rules cannot override user safety constraints.
	parts := []wording.Text{wording.Plain("Follow these rules in addition to <instructions>. Global required rules take precedence over workspace or folder rules if they conflict.")}
	parts = appendRuleGroup(parts, "required_rules", active[:required])
	parts = appendRuleGroup(parts, "preferred_rules", active[required:])
	return wording.LineBlock("user_rules", wording.Join("\n", parts...))
}

func appendRuleGroup(parts []wording.Text, tag string, items []Rule) []wording.Text {
	if len(items) == 0 {
		return parts
	}
	blocks := make([]wording.Text, len(items))
	for i, r := range items {
		blocks[i] = RenderOne(r)
	}
	return append(parts, wording.LineBlock(tag, wording.Join("\n", blocks...)))
}

// The attributes of a block that a rule and a file of instructions both have.
const (
	layerAttr = "layer"
	pathAttr  = "path"
)

// RenderOne renders one rule as a block of a notice.
func RenderOne(r Rule) wording.Text {
	attrs := []wording.Attr{
		wording.NewAttr("id", r.Slug),
		wording.NewAttr(layerAttr, string(r.Layer)),
		wording.NewAttr("required", strconv.FormatBool(r.Required)),
		wording.NewAttr("priority", string(cmp.Or(r.Priority, PriorityNormal))),
	}
	if r.Path != "" {
		attrs = append(attrs, wording.NewAttr(pathAttr, r.Path))
	}
	if len(r.Paths) > 0 {
		attrs = append(attrs, wording.NewAttr("paths", strings.Join(r.Paths, ",")))
	}
	fact := wording.Rule{Key: r.Key, Slug: r.Slug, Layer: string(r.Layer), Path: r.Path, Paths: r.Paths}
	return wording.Block("rule", wording.Tell(wording.Fact{Rule: &fact}, strings.TrimRight(r.Body, "\n")), attrs...)
}

// RenderInstructions renders a whole file of instructions as a block of a
// notice.
func RenderInstructions(layer Layer, path, text string) wording.Text {
	fact := wording.Rule{Key: path, Layer: string(layer), Path: path}
	return wording.Block("instructions", wording.Tell(wording.Fact{Rule: &fact}, text),
		wording.NewAttr(layerAttr, string(layer)), wording.NewAttr(pathAttr, path))
}
