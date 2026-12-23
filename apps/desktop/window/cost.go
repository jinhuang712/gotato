package window

import (
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// The kinds of token a cost is split into, in the order the card lists them.
const (
	costOutput = iota
	costInput
	costCached
	costKinds
)

// costKindNames name the kinds of token as the person reads them.
var costKindNames = [costKinds]string{"Output", "Input", "Cached"}

// The sources a cost comes from, in the order the card lists them.
const (
	costFromConversation = iota
	costFromImages
	costFromFiles
	costFromCommands
	costFromWeb
	costFromCompaction
	costSources
)

// costSourceNames name the sources as the person reads them.
var costSourceNames = [costSources]string{"Conversation", "Images", "Files", "Commands", "Web", "Compaction"}

// costShare is one part of a cost.
type costShare struct {
	Name string
	Cost float64
}

// costSummary is what the Cost card shows: the total, and the same total split
// by kind of token and by source.
type costSummary struct {
	Total float64
	// Kinds always holds the three kinds, in order.
	Kinds []costShare
	// Sources holds the sources that cost something, in order.
	Sources []costShare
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

// costOf splits what the requests of a conversation cost. It is not known
// when some request that used tokens has no rates, as spent is not.
func (u *usage) costOf(requests []timeline.TurnUsage) (costSummary, bool) {
	total, known := u.spent(requests)
	if !known {
		return costSummary{}, false
	}
	var kinds [costKinds]float64
	var sources [costSources]float64
	for _, t := range requests {
		split, ok := u.splitOf(t)
		if !ok || t.Usage == (models.Usage{}) {
			continue
		}
		kinds[costOutput] += split.Output
		kinds[costInput] += split.Fresh + split.Written
		kinds[costCached] += split.Read
		spread(&sources, t, split)
	}
	out := costSummary{Total: total}
	for i, cost := range kinds {
		out.Kinds = append(out.Kinds, costShare{costKindNames[i], cost})
	}
	for i, cost := range sources {
		if cost > 0 {
			out.Sources = append(out.Sources, costShare{costSourceNames[i], cost})
		}
	}
	return out, true
}

// spread adds what one request cost to the sources. A compaction's request is
// the compaction's whole. The input of any other is shared out by the
// estimated tokens of its parts, and the rest of it, with the output, is the
// conversation's.
func spread(sources *[costSources]float64, t timeline.TurnUsage, split timeline.CostSplit) {
	if t.IsCompaction() {
		sources[costFromCompaction] += split.Read + split.Written + split.Fresh + split.Output
		return
	}
	input := split.Read + split.Written + split.Fresh
	rest := input
	if r := t.Request; r != nil && r.Total > 0 {
		for _, result := range r.Results {
			source := costSourceOf(result.Tool)
			if source == costFromConversation {
				continue
			}
			// [CONTRACT] the sources add up to the cost, so no source takes more than is left.
			part := min(input*float64(result.Tokens)/float64(r.Total), rest)
			sources[source] += part
			rest -= part
		}
	}
	sources[costFromConversation] += split.Output + rest
}
