package timeline

import (
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// recordRequest sizes the request by the kinds of its parts, as estimated.
func (c *Context) recordRequest(e core.ContextBuilt) {
	c.PrefixStable = c.PrefixHash != "" && c.PrefixHash == e.PrefixHash
	c.PrefixHash = e.PrefixHash
	c.SystemTokens, c.ToolDefsTokens, c.SegmentsTokens, c.HistoryTokens, c.ToolResultsTokens, c.NoticeTokens = 0, 0, 0, 0, 0, 0
	for _, part := range e.Parts {
		switch part.Kind {
		case core.ContextPartKindInstruction:
			c.SystemTokens += part.Tokens
		case core.ContextPartKindTools:
			c.ToolDefsTokens += part.Tokens
		case core.ContextPartKindSegment:
			c.SegmentsTokens += part.Tokens
		case core.ContextPartKindToolResult:
			c.ToolResultsTokens += part.Tokens
		case core.ContextPartKindNotice:
			c.NoticeTokens += part.Tokens
		default:
			c.HistoryTokens += part.Tokens
		}
	}
	c.TotalTokens = c.SystemTokens + c.ToolDefsTokens + c.SegmentsTokens + c.HistoryTokens + c.ToolResultsTokens + c.NoticeTokens
}

// at is c, which holds estimates, in the provider's tokens.
func (c *Context) at(rate TokenRate) Context {
	out := *c
	for _, tokens := range []*int{
		&out.SystemTokens, &out.ToolDefsTokens, &out.SegmentsTokens, &out.HistoryTokens, &out.ToolResultsTokens, &out.NoticeTokens, &out.TotalTokens,
	} {
		*tokens = rate.Tokens(*tokens)
	}
	return out
}

// requestCounted takes what a model call used, whose input is the provider's
// count of the last request. A call that was stopped or broke off may have none.
func (s *State) requestCounted(used models.Usage) {
	if rate := TokenRateOf(used.InputTokens, s.context.TotalTokens); rate > 0 {
		s.contents.counted(rate)
	}
}
