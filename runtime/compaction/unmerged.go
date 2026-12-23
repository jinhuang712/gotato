package compaction

import (
	"cmp"
	"slices"

	"github.com/jinhuang712/gotato/core"
)

// closedOver lists, oldest first, every Segment the Context stands for, with
// where its Messages are: the Segments it holds, and in place of a merged one
// those it stands for.
func closedOver(segments []core.Segment) []core.MergedSegment {
	var out []core.MergedSegment
	for _, segment := range segments {
		out = append(out, unmerged(segment)...)
	}
	slices.SortStableFunc(out, func(a, b core.MergedSegment) int { return cmp.Compare(a.Number, b.Number) })
	return out
}

// unmerged lists the Segments that segment stands for: itself when it merged
// none.
func unmerged(segment core.Segment) []core.MergedSegment {
	if len(segment.Merged) > 0 {
		return segment.Merged
	}
	return []core.MergedSegment{{Number: segment.Number, From: segment.From, To: segment.To, Source: segment.Source}}
}
