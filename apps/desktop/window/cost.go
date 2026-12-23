package window

import (
	"maps"
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// costGroup is a line of the Cost card for some kinds of token together, in the
// color of the first.
type costGroup struct {
	name  string
	kinds []tokenKind
}

const costGroupCount = 3

// costGroups split a cost by kind of token, in the order the card lists them.
var costGroups = [costGroupCount]costGroup{
	{"Output", []tokenKind{tokenOutput}},
	{"Input", []tokenKind{tokenFresh, tokenWrite}},
	{"Cached", []tokenKind{tokenHit}},
}

// The sources a cost comes from, in the order the card lists them.
const (
	costFromConversation = iota
	costFromImages
	costFromFiles
	costFromCommands
	costFromWeb
	costFromCompaction
	costSourceCount
)

// costSources are the names and the icons of the sources.
var costSources = [costSourceCount]struct {
	name string
	mark *ui.SVG
}{
	{"Conversation", icon(`<path d="M3 4.8A1.8 1.8 0 0 1 4.8 3h6.4A1.8 1.8 0 0 1 13 4.8v4.4a1.8 1.8 0 0 1-1.8 1.8H7l-2.8 2.3V11A1.6 1.6 0 0 1 3 9.4z"/>`)},
	{"Images", icon(`<rect x="2.5" y="3" width="11" height="10" rx="2"/><circle cx="6" cy="6.4" r="1.1"/><path d="m3 11.6 3.2-3 2.2 2 2-1.8 2.8 2.6"/>`)},
	{"Files", icon(`<path d="M9 2.5H5A1.5 1.5 0 0 0 3.5 4v8A1.5 1.5 0 0 0 5 13.5h6a1.5 1.5 0 0 0 1.5-1.5V6z"/><path d="M9 2.5V6h3.5"/>`)},
	{"Commands", icon(`<rect x="2.5" y="3" width="11" height="10" rx="2"/><path d="m5.2 6.2 1.9 1.8-1.9 1.8M8.6 10h2.3"/>`)},
	{"Web", icon(`<circle cx="8" cy="8" r="5.6"/><path d="M2.4 8h11.2M8 2.4c3.2 3.4 3.2 7.8 0 11.2M8 2.4c-3.2 3.4-3.2 7.8 0 11.2"/>`)},
	{"Compaction", icon(`<path d="M8 2v4M5.8 4.2 8 6.2l2.2-2M8 14v-4M5.8 11.8 8 9.8l2.2 2M3 8h10"/>`)},
}

// costSourceOf is the source the results of a Tool belong to. A Tool with no
// source of its own is the conversation's.
func costSourceOf(tool string) int {
	switch tool {
	case contract.ToolView:
		return costFromImages
	case contract.ToolRead:
		return costFromFiles
	case contract.ToolBash:
		return costFromCommands
	case contract.ToolWebFetch, contract.ToolWebSearch:
		return costFromWeb
	}
	return costFromConversation
}

// costFigures is what the Cost card shows: the total, and the same total split
// by kind of token and by source. They are known when requests used tokens and
// the model of each has rates.
type costFigures struct {
	known   bool
	total   float64
	groups  [costGroupCount]float64
	sources [costSourceCount]float64
}

// figures sums up the series for its card. The sources group what the Cost view
// splits by content: a compaction and the results of some Tools have their own,
// and the rest is the conversation's.
func (s *costSeries) figures() costFigures {
	if !s.priced || len(s.requests) == 0 {
		return costFigures{}
	}
	out := costFigures{known: true, total: s.total}
	for i, group := range costGroups {
		for _, kind := range group.kinds {
			out.groups[i] += s.amounts[kind]
		}
	}
	for kind, amount := range s.split.contents {
		switch kind {
		case contentCompaction:
			out.sources[costFromCompaction] += amount
		case contentResults:
		default:
			out.sources[costFromConversation] += amount
		}
	}
	// In one order, so that the same requests give the same sums to the last bit.
	for _, tool := range slices.Sorted(maps.Keys(s.split.tools)) {
		out.sources[costSourceOf(tool)] += s.split.tools[tool]
	}
	return out
}
