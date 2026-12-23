package core

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// buildView makes the Tools of the Session from what the host supplied. The
// fixed base Tools (WithTools, active ToolSets, and pick and call) sort by ID at
// the front, and the Tools of the ToolSources follow in source order, so a Tool
// of a ToolSource never shifts the definitions before it. It cannot fail: intake
// checked every Tool, and no two of them share an ID (rootName, qualify).
func (r *toolRegistry) buildView(got hostTools) *toolView {
	v := &toolView{names: map[string]callableTool{}, capped: map[string]models.ToolEffect{}, reaches: r.reaches()}
	root, supplied := withNames(r.withinCap(v, r.root)), withNames(r.withinCap(v, got.declared))
	v.declared, v.reached = slices.Clone(root), r.withinCap(v, got.reached)
	catalog := []string{pickText}
	for i, set := range r.sets {
		tools := r.withinCap(v, set.qualified(got.sets[i].tools))
		v.sets = append(v.sets, set.status(got.sets[i], tools))
		offered := slices.DeleteFunc(tools, func(entry toolEntry) bool { return r.filter != nil && !got.kept[entry.spec.ID] })
		if set.mode == modeActive {
			v.declared = append(v.declared, offered...)
			continue
		}
		v.reached = append(v.reached, offered...)
		catalog = append(catalog, set.catalogEntry(got.sets[i], offered)...)
	}
	if v.reaches {
		pick := &pickTool{view: v, searcher: r.searcher, description: strings.Join(catalog, "\n\n")}
		v.declared = append(v.declared, toolEntry{tool: pick, spec: pick.Spec()}, toolEntry{tool: throughTool{}, spec: throughTool{}.Spec()})
	}
	slices.SortFunc(v.declared, bySpecID)
	v.declared = append(v.declared, supplied...)
	slices.SortFunc(v.reached, bySpecID)
	v.name(slices.Concat(root, supplied))
	return v
}

// withinCap is the entries of tools that the Effect cap lets through. The others
// are left out entirely: v keeps only that they exist, for the call that names
// one.
func (r *toolRegistry) withinCap(v *toolView, tools []toolEntry) []toolEntry {
	allowed := make([]toolEntry, 0, len(tools))
	for _, entry := range tools {
		if r.maxEffect != models.ToolEffectUnspecified && !entry.spec.Effect.Within(r.maxEffect) {
			v.capped[entry.spec.ID] = entry.spec.Effect
			continue
		}
		allowed = append(allowed, entry)
	}
	return allowed
}

// withNames gives each of tools that has no Name its ID as one, in place.
func withNames(tools []toolEntry) []toolEntry {
	for i := range tools {
		tools[i].spec.Name = cmp.Or(tools[i].spec.Name, tools[i].spec.ID)
	}
	return tools
}

// name fills names from the Tools of the view. A Tool of the root surface
// answers to its Name too, so a Model that writes the bare name still resolves.
func (v *toolView) name(rootSurface []toolEntry) {
	for _, entry := range v.reached {
		v.names[entry.spec.ID] = callableTool{toolEntry: entry, behindCall: true}
	}
	for _, entry := range v.declared {
		v.names[entry.spec.ID] = callableTool{toolEntry: entry}
	}
	for _, entry := range rootSurface {
		// [CONTRACT] an ID names its own Tool, behind call or declared: another Tool with that Name does not take its calls.
		if _, taken := v.names[entry.spec.Name]; !taken {
			v.names[entry.spec.Name] = callableTool{toolEntry: entry}
		}
	}
}

// qualified is the Tools the ToolSet supplied under their IDs in the Session, in
// ID order.
func (s *installedSet) qualified(tools []toolEntry) []toolEntry {
	out := make([]toolEntry, 0, len(tools))
	for _, entry := range withNames(slices.Clone(tools)) {
		entry.spec.ID = qualify(s.name, entry.spec.ID)
		out = append(out, entry)
	}
	slices.SortFunc(out, bySpecID)
	return out
}

// status is what ToolSets reports of the ToolSet, whose Tools within the Effect
// cap are tools.
func (s *installedSet) status(answer setAnswer, tools []toolEntry) ToolSetStatus {
	return ToolSetStatus{Name: s.name, Description: answer.description, Unavailable: answer.failure != nil, Tools: specsOf(tools)}
}

// catalogEntry is the entry of a ToolSet behind call in the description of pick,
// as its install mode shows it: none for one that is available and has nothing
// to offer.
func (s *installedSet) catalogEntry(answer setAnswer, offered []toolEntry) []string {
	if len(offered) == 0 && answer.failure == nil {
		return nil
	}
	entry := s.name
	if description := strings.TrimSpace(answer.description); description != "" {
		entry += " — " + description
	}
	switch {
	case answer.failure != nil:
		entry += " (unavailable now; no tools)"
	case s.mode == modeFolded:
		entry += fmt.Sprintf(" (%d tools; query %q to list them)", len(offered), s.name)
	default:
		ids := make([]string, 0, len(offered))
		for _, tool := range offered {
			ids = append(ids, tool.spec.ID)
		}
		entry += "\n  " + strings.Join(ids, ", ")
	}
	return []string{entry}
}
