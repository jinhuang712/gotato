package compaction

import (
	"regexp"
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
	// resultRefsInLine matches the refs that end a tool call line, `[result:c1 result:c2]`.
	resultRefsInLine = regexp.MustCompile(`\[((?:result:[^\s\[\]]+ ?)+)\]$`)
	// msgRefLine matches the line a Segment writes after a kept Message.
	msgRefLine = regexp.MustCompile(`^ref (msg:\S+)$`)
	// callsRefInLine matches the ref that ends the line of a group of calls.
	callsRefInLine = regexp.MustCompile(`\[(calls:[^\s\[\]]+)\]$`)
	// anyRef matches a ref wherever a Recap states one.
	anyRef = regexp.MustCompile(`\b(?:result|msg|calls):[^\s\[\]()"',;<>]+`)
)

// segmentRefs lists the refs a Segment's own Messages carry, read only from
// the parts the system wrote (a user's words carry no tag and are never
// scanned): those of the Messages it kept, and those of its tool results.
func segmentRefs(segment core.Segment) (msgs, results []string) {
	for _, message := range segment.Messages {
		for _, part := range message.Parts {
			switch part.Metadata[core.MetaTag] {
			case core.TagSegment:
				msgs = appendMsgRefs(msgs, part.Text)
			case core.TagToolCalls:
				results = appendResultRefs(results, part.Text)
			}
		}
	}
	return msgs, results
}

// callsRefs lists the refs of groups of Tool calls that a Segment's own
// Messages carry.
func callsRefs(segment core.Segment) []string {
	var out []string
	for _, message := range segment.Messages {
		for _, part := range message.Parts {
			if part.Metadata[core.MetaTag] == core.TagToolCalls {
				out = appendCallsRefs(out, part.Text)
			}
		}
	}
	return out
}

// appendCallsRefs appends the ref that ends a line of a group of Tool calls.
func appendCallsRefs(refs []string, text string) []string {
	for line := range strings.SplitSeq(text, "\n") {
		if m := callsRefInLine.FindStringSubmatch(line); m != nil {
			refs = append(refs, m[1])
		}
	}
	return refs
}

// appendMsgRefs appends the ref of each kept Message that the Segment text
// names on a line of its own.
func appendMsgRefs(msgs []string, text string) []string {
	for line := range strings.SplitSeq(text, "\n") {
		if m := msgRefLine.FindStringSubmatch(line); m != nil {
			msgs = append(msgs, m[1])
		}
	}
	return msgs
}

// appendResultRefs appends the refs that end the tool call lines of text.
func appendResultRefs(results []string, text string) []string {
	for line := range strings.SplitSeq(text, "\n") {
		if m := resultRefsInLine.FindStringSubmatch(line); m != nil {
			results = append(results, strings.Fields(m[1])...)
		}
	}
	return results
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
	var refs []string
	msgs, results := segmentRefs(segment)
	refs = append(refs, msgs[:min(len(msgs), digestMsgRefs)]...)
	refs = append(refs, results[:min(len(results), digestResultRefs)]...)
	if len(refs) > 0 && (len(msgs) > digestMsgRefs || len(results) > digestResultRefs) {
		refs = append(refs, "…")
	}
	return refsText(refs)
}
