package compaction

import (
	"regexp"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
)

// The refs a digest line keeps: at most digestMsgRefs of the Messages a Segment
// kept and digestResultRefs of its tool results, in the order they come in the
// Segment. A Segment that has none (one written before refs, or whose calls
// were counted past the line cap) is named by its number, which read_segment
// reads.
const (
	digestMsgRefs    = 4
	digestResultRefs = 4
	// digestMergedRefs is how many refs a digest line takes from the Recap of
	// a merged Segment that the cut of the line left out.
	digestMergedRefs = 8
)

var (
	// resultRefsInLine matches the refs that end a tool call line, such as
	// `[result:c1 result:c2]`.
	resultRefsInLine = regexp.MustCompile(`\[((?:result:[^\s\[\]]+ ?)+)\]$`)
	// msgRefLine matches the line a Segment writes after a kept Message.
	msgRefLine = regexp.MustCompile(`^ref (msg:\S+)$`)
	// callsRefInLine matches the ref that ends the line of a group of calls.
	callsRefInLine = regexp.MustCompile(`\[(calls:[^\s\[\]]+)\]$`)
	// anyRef matches a ref wherever a Recap states one.
	anyRef = regexp.MustCompile(`\b(?:result|msg|calls):[^\s\[\]()"',;<>]+`)
)

// segmentRefs are the refs a Segment's own Messages carry, read only from the
// Parts the system wrote: a user's words carry no tag and are never scanned.
type segmentRefs struct {
	// messages are those of the Messages it kept, results those of its tool
	// results, and calls those of its groups of Tool calls.
	messages, results, calls []string
}

// refsOf lists the refs of segment.
func refsOf(segment core.Segment) segmentRefs {
	var refs segmentRefs
	for _, message := range segment.Messages {
		for _, part := range message.Parts {
			switch part.Metadata[core.MetaTag] {
			case core.TagSegment:
				refs.messages = append(refs.messages, refsIn(part.Text, msgRefLine)...)
			case core.TagToolCalls:
				refs.results = append(refs.results, refsIn(part.Text, resultRefsInLine)...)
				refs.calls = append(refs.calls, refsIn(part.Text, callsRefInLine)...)
			}
		}
	}
	return refs
}

// refsIn returns the refs that form, which matches a line, finds in body.
func refsIn(body string, form *regexp.Regexp) []string {
	var refs []string
	for line := range strings.SplitSeq(body, "\n") {
		if found := form.FindStringSubmatch(line); found != nil {
			refs = append(refs, strings.Fields(found[1])...)
		}
	}
	return refs
}

// refsText writes refs for a digest line, or "" when there are none.
func refsText(refs []string) string {
	if len(refs) == 0 {
		return ""
	}
	return " Refs: " + strings.Join(refs, " ") + "."
}

// digestMergedRecap clips a prior Recap and adds the first references
// that would disappear, once each and in the order they occur.
func digestMergedRecap(recap string) string {
	// [DATA-LOSS] clipping runes and slicing bytes must use the same encoding even for a custom store.
	body := strings.ToValidUTF8(withoutHeading(recap), "�")
	shown := clip(body, digestMergedChars)
	if shown == body {
		return body
	}
	cut := len(shown) - len("…")
	seen := make(map[string]bool)
	var refs []string
	for _, span := range anyRef.FindAllStringIndex(body, -1) {
		// [DATA-LOSS] neither a partial ID nor an ID touching the ellipsis reads back correctly.
		if span[0] < cut && span[1] >= cut {
			cut = span[0]
		}
		ref := body[span[0]:span[1]]
		if span[1] > cut && !seen[ref] {
			refs = append(refs, ref)
		}
		seen[ref] = true
		if len(refs) > digestMergedRefs {
			refs[digestMergedRefs] = "…"
			break
		}
	}
	return body[:cut] + "…" + refsText(refs)
}

// ownDigestRefs writes the refs a Segment's own Messages carry, as many as a
// digest line keeps.
func ownDigestRefs(segment core.Segment) string {
	carried := refsOf(segment)
	refs := slices.Concat(
		carried.messages[:min(len(carried.messages), digestMsgRefs)],
		carried.results[:min(len(carried.results), digestResultRefs)])
	if len(carried.messages) > digestMsgRefs || len(carried.results) > digestResultRefs {
		refs = append(refs, "…")
	}
	return refsText(refs)
}
