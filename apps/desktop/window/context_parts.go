package window

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

const (
	partInstructions = iota
	partTools
	partSegments
	partConversation
	partResults
	partNotices
	partCount
)

// partNames name the parts of a request as the person reads them, in the
// order of look.parts.
var partNames = [partCount]string{"Instructions", "Tools", "Summaries", "Conversation", "Tool results", "Notices"}

// partTokens are the tokens of the parts of the last request.
func partTokens(ctx timeline.Context) [partCount]int {
	return [...]int{ctx.SystemTokens, ctx.ToolDefsTokens, ctx.SegmentsTokens, ctx.HistoryTokens, ctx.ToolResultsTokens, ctx.NoticeTokens}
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

// percent turns a share into a percentage, and half is half of one.
const (
	percent = 100
	half    = 0.5
)

// shareText writes a share between 0 and 1 as a percentage, and one above
// nothing but under 1% as "<1%", so a share in use never reads as none.
func shareText(v float64) string {
	if v > 0 && v*percent < half {
		return "<1%"
	}
	return fmt.Sprintf("%.0f%%", v*percent)
}
