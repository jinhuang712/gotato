package timeline

import "github.com/jinhuang712/gotato/core"

// recordRequest sizes the request by the kinds of its parts.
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
