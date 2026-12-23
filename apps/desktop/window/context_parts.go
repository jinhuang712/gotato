package window

import (
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// partKind is a part of a request, and so of the Context.
type partKind int

const (
	partInstructions partKind = iota
	partTools
	partSegments
	partConversation
	partResults
	partNotices
	partCount
)

// partSigns are the signs of the parts, in the card, on the page and in what a
// bar says of itself.
var partSigns = [partCount]sign{
	partInstructions: {"Instructions", iconToolRead, colors.parts[partInstructions]},
	partTools: {"Tools",
		icon(`<path d="M13.2 6.7a3.9 3.9 0 0 1-4.8 2.2l-4.2 4.2a1.33 1.33 0 1 1-1.9-1.9L6.6 7A3.85 3.85 0 0 1 11 2l-2.4 2.4.4 2 2 .4 2.4-2.4a4 4 0 0 1-.2 2.3Z"/>`),
		colors.parts[partTools]},
	partSegments:     {"Segments", menuLayers, colors.parts[partSegments]},
	partConversation: {"Conversation", iconChat, colors.parts[partConversation]},
	partResults:      {"Tool results", iconToolBash, colors.parts[partResults]},
	partNotices: {"Notices",
		icon(`<path d="M6.5 13.4a1.8 1.8 0 0 0 3 0M8 1v1m4.3 4.3a4.3 4.3 0 0 0-8.6 0c0 3.1-1.5 3.1-1.5 5h11.6c0-1.9-1.5-1.9-1.5-5Z"/>`),
		colors.parts[partNotices]},
}

// partTokens are the tokens of the parts of the last request.
func partTokens(ctx timeline.Context) [partCount]int {
	return [partCount]int{
		partInstructions: ctx.SystemTokens, partTools: ctx.ToolDefsTokens, partSegments: ctx.SegmentsTokens,
		partConversation: ctx.HistoryTokens, partResults: ctx.ToolResultsTokens, partNotices: ctx.NoticeTokens,
	}
}

// partsGap is the room between two parts of the bar, and partsRound rounds
// the corners of a part and of its mark.
const (
	partsGap   = 2
	partsRound = 2
)

// partsBar and the full meter keep the same scale, category colors and order.
func (v *cardsView) partsBar(ctx timeline.Context, height float32) ui.Element {
	return v.a.contextMeter(ctx, v.a.picker.windowTokens(), height, nil)
}
