package core

import (
	"cmp"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// toolView is the Tools of a Session at one moment: what a request declares,
// what is behind call, and what a call may name. Nobody changes one. A refresh
// builds a new view (toolRegistry.buildView) and shows it whole, so a reader
// needs no lock, and a Turn resolves its calls in the view its request showed.
type toolView struct {
	// declared are the Tools a request lists, in its order.
	declared []toolEntry
	// reached are the Tools behind call, by ID.
	reached []toolEntry
	// names are the Tools by every name a call may use.
	names map[string]callableTool
	// capped are the Tools the Effect cap hides, by ID, with the Effect of each.
	capped map[string]models.ToolEffect
	// sets are the installed ToolSets as their last resolution left them.
	sets []ToolSetStatus
	// reaches says the Session has something behind call, available now or not.
	reaches bool
}

// callableTool is a Tool as a name finds it. behindCall says that the Model runs it
// through call, since the request does not declare it.
type callableTool struct {
	toolEntry

	behindCall bool
}

// specs are the definitions a request declares, in its order.
func (v *toolView) specs() []models.ToolSpec { return specsOf(v.declared) }

func specsOf(entries []toolEntry) []models.ToolSpec {
	specs := make([]models.ToolSpec, 0, len(entries))
	for _, entry := range entries {
		specs = append(specs, entry.spec)
	}
	return specs
}

// visibleIDs lists the Tools the request declares, for the message of a call
// that did not resolve.
func (v *toolView) visibleIDs() string {
	if len(v.declared) == 0 {
		return "(none)"
	}
	ids := make([]string, 0, len(v.declared))
	for _, entry := range v.declared {
		ids = append(ids, entry.spec.ID)
	}
	slices.Sort(ids)
	return strings.Join(ids, ", ")
}

// unavailable names the ToolSets that did not resolve, in install order.
func (v *toolView) unavailable() []string {
	var names []string
	for _, set := range v.sets {
		if set.Unavailable {
			names = append(names, set.Name)
		}
	}
	return names
}

// unavailableSet names the installed ToolSet that is unavailable now and whose
// namespace holds id, or returns "". A ToolSet's name holds no dot, and no
// root Tool takes a name in its namespace (rootName), so the first part of id
// names one ToolSet.
func (v *toolView) unavailableSet(id string) string {
	if set, _, qualified := splitQualified(id); qualified && slices.Contains(v.unavailable(), set) {
		return set
	}
	return ""
}

// bySpecID orders Tools by their IDs.
func bySpecID(a, b toolEntry) int { return compareSpecs(a.spec, b.spec) }

func compareSpecs(a, b models.ToolSpec) int { return cmp.Compare(a.ID, b.ID) }

// qualify is the ID of a ToolSet's Tool in the Session: <set>.<local>.
func qualify(set, local string) string { return set + "." + local }

// splitQualified takes apart what qualify joined. qualified is false for an ID
// with no dot.
func splitQualified(id string) (set, local string, qualified bool) { return strings.Cut(id, ".") }
