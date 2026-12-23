package wire

import (
	"slices"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// maxAnthropicCacheMarkers is the provider's limit on cache_control markers per
// request.
const maxAnthropicCacheMarkers = 4

// anthropicBreakpoints is where the cache of a request is to be kept: where
// the request asks, and where its last Round started when the reasoning of
// earlier Rounds is left out.
func anthropicBreakpoints(request models.ModelRequest, facts models.ModelFacts) []models.CacheBreakpoint {
	if !facts.RoundReasoning {
		return request.CacheBreakpoints
	}
	return withRoundBreakpoint(request.CacheBreakpoints, request.Messages)
}

// withRoundBreakpoint adds a cache marker on the last user Message before the
// final Message, in prefix order. When a new Round leaves the last Round's
// reasoning out, the request differs from the last one at its first thinking
// block, so the entry cached at the end of the last request no longer
// matches, and the provider looks back only about 20 blocks from a marker for
// an earlier one. This marker sits where the last Round started, whose prefix
// every request since has shared: the first request of a Round reads the
// cache up to the Round before it, and a request in a tool loop up to its own
// Round's start.
func withRoundBreakpoint(breakpoints []models.CacheBreakpoint, messages []models.Message) []models.CacheBreakpoint {
	if len(messages) <= 1 {
		return breakpoints
	}
	start := roundStart(messages[:len(messages)-1])
	if start < 0 {
		return breakpoints
	}
	marker := models.CacheBreakpoint{After: models.CacheAnchorAfterMessage, Index: start}
	out := make([]models.CacheBreakpoint, 0, len(breakpoints)+1)
	placed := false
	for _, point := range breakpoints {
		if !placed && point.After == models.CacheAnchorAfterMessage && point.Index >= start {
			if point.Index > start {
				out = append(out, marker)
			}
			placed = true
		}
		out = append(out, point)
	}
	if !placed {
		out = append(out, marker)
	}
	return out
}

// anthropicCacheMarker is a cache_control marker. With a retention of an hour or
// more it asks for the longest ttl, whose cache write costs twice the input
// price; the default, five minutes, costs 1.25 times.
func anthropicCacheMarker(retention time.Duration) anthropicBlock {
	marker := anthropicBlock{"type": "ephemeral"}
	if retention >= time.Hour {
		marker["ttl"] = "1h"
	}
	return marker
}

// markCache places marker at the breakpoints, each once. ends holds the block
// a marker after each Message goes on. When there are more breakpoints than
// the provider takes, the last ones win: they cover the longest prefixes.
func (p *anthropicRequest) markCache(breakpoints []models.CacheBreakpoint, ends []anthropicBlock, marker anthropicBlock) {
	var points []models.CacheBreakpoint
	for _, point := range breakpoints {
		if point.After != models.CacheAnchorAfterMessage {
			point.Index = 0
		}
		if p.takesMarker(point, ends) && !slices.Contains(points, point) {
			points = append(points, point)
		}
	}
	for _, point := range points[max(0, len(points)-maxAnthropicCacheMarkers):] {
		switch point.After {
		case models.CacheAnchorAfterSystem:
			p.System[len(p.System)-1]["cache_control"] = marker
		case models.CacheAnchorAfterTools:
			p.Tools[len(p.Tools)-1].CacheControl = marker
		case models.CacheAnchorAfterMessage:
			ends[point.Index]["cache_control"] = marker
		}
	}
}

// takesMarker reports whether a breakpoint falls on something the request
// sends.
func (p *anthropicRequest) takesMarker(point models.CacheBreakpoint, ends []anthropicBlock) bool {
	switch point.After {
	case models.CacheAnchorAfterSystem:
		return len(p.System) > 0
	case models.CacheAnchorAfterTools:
		return len(p.Tools) > 0
	case models.CacheAnchorAfterMessage:
		return ends[point.Index] != nil
	}
	return false
}

// markableEnd is the last of blocks a marker can go on, or nil when there is
// none: the provider takes no marker on thinking.
func markableEnd(blocks []anthropicBlock) anthropicBlock {
	for _, block := range slices.Backward(blocks) {
		if kind := block["type"]; kind != "thinking" && kind != "redacted_thinking" {
			return block
		}
	}
	return nil
}
