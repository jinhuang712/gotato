package compaction

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// The sizes of a digest built by code (mergeDigest): digestMaxBytes counts
// bytes, the others count characters (runes) of one piece of text.
const (
	digestMaxBytes     = 4000
	digestUserChars    = 160
	digestUsersPerSeg  = 3
	digestRecapChars   = 300
	digestMergedChars  = 1200
	digestToolsPerLine = 5
	// digestNoteBytes is the room past digestMaxBytes for the note of what was
	// left out.
	digestNoteBytes = 120
)

// mergeRecapOf names a Segment for the ask of a merge and gives what stands
// for it there: its Recap with its refs, or the digest of a Segment that has no
// Recap.
func mergeRecapOf(segment core.Segment, loc *time.Location) (name, recap string) {
	name = "segment " + rangeLabel(segment.Numbers())
	if len(segment.Merged) > 0 {
		name += ", merged earlier, the far past"
	}
	if from, to := digestTimes(segment, loc); from != "" {
		name += ", " + from
		if to != "" {
			name += " to " + to
		}
	}
	recap = strings.TrimSpace(segment.Recap)
	if recap == "" {
		name += ", no recap: its conversation and tool calls"
		recap = mergeDigest([]core.Segment{segment}, loc)
	} else if len(segment.Merged) == 0 {
		// An earlier merge already carries its refs in the full Recap.
		if refs := ownDigestRefs(segment); refs != "" {
			recap += "\n" + strings.TrimSpace(refs)
		}
	}
	return name, recap
}

// mergeDigest is the Recap of a merge when no model writes it: a digest built
// by code, deterministic, under `## What happened`, so it passes the same rules
// as a Recap the model writes. For each Segment it has one line with its times,
// the start of its user Messages, its tool calls counted by tool, and its own
// Recap cut short; a merged Segment among them contributes the start of its
// Recap. The whole is held to 4,000 bytes by dropping the oldest lines, and the
// text, with the note of what was left out, is cut at a rune boundary to 120
// bytes more than that, which only a single line that is longer can reach.
func mergeDigest(segments []core.Segment, loc *time.Location) string {
	if loc == nil {
		loc = time.UTC
	}
	lines := make([]string, 0, len(segments))
	for _, segment := range segments {
		lines = append(lines, digestLine(segment, loc))
	}
	const heading = "## What happened\n"
	dropped := 0
	for len(lines) > 1 && len(heading)+len(strings.Join(lines, "\n")) > digestMaxBytes {
		lines = lines[1:]
		dropped++
	}
	var b strings.Builder
	b.WriteString(heading)
	if dropped > 0 {
		fmt.Fprintf(&b, "- … %d earlier lines left out; read_segment returns the Segments.\n", dropped)
	}
	b.WriteString(strings.Join(lines, "\n"))
	return cutRunes(b.String(), digestMaxBytes+digestNoteBytes)
}

func digestLine(segment core.Segment, loc *time.Location) string {
	label := "Segment " + rangeLabel(segment.Numbers())
	if len(segment.Numbers()) > 1 {
		label = "Segments " + rangeLabel(segment.Numbers()) + " (merged earlier)"
	}
	span := ""
	if from, to := digestTimes(segment, loc); from != "" {
		span = ", " + from
		if to != "" {
			span += " to " + to
		}
	}
	line := "- " + label + span + ":"
	if len(segment.Merged) > 0 {
		return line + " " + digestMergedRecap(segment.Recap)
	}
	if users, more := digestUsers(segment); users != "" {
		line += " the user wrote " + users + moreUsers(more)
	}
	if tools := toolCounts(segment.ToolCalls); tools != "" {
		line += " " + tools + "."
	}
	if recap := withoutHeading(segment.Recap); recap != "" {
		line += " Its recap: " + clip(recap, digestRecapChars)
	}
	return line + ownDigestRefs(segment)
}

// digestTimes formats when a Segment started and ended for its digest line:
// from is "" when the start is not known, and to when the end is not.
func digestTimes(segment core.Segment, loc *time.Location) (from, to string) {
	if !segment.From.IsZero() {
		from = segment.From.In(loc).Format("2006-01-02 15:04")
		if !segment.To.IsZero() {
			to = segment.To.In(loc).Format("2006-01-02 15:04")
		}
	}
	return from, to
}

// digestUsers quotes the start of a Segment's first user Messages for its
// digest line, or "", and counts those left out.
func digestUsers(segment core.Segment) (quoted string, more int) {
	users := userTexts(segment)
	if len(users) == 0 {
		return "", 0
	}
	shown := users[:min(len(users), digestUsersPerSeg)]
	for i := range shown {
		shown[i] = `"` + clip(shown[i], digestUserChars) + `"`
	}
	return strings.Join(shown, " / "), len(users) - len(shown)
}

// moreUsers ends the quoted user Messages of a digest line, counting those
// left out.
func moreUsers(more int) string {
	if more > 0 {
		return fmt.Sprintf(" / and %d more.", more)
	}
	return "."
}

// userTexts returns the user's own words in a Segment, one per Message: its
// untagged user text.
func userTexts(segment core.Segment) []string {
	var out []string
	for _, message := range segment.Messages {
		if message.Role != models.RoleUser {
			continue
		}
		var parts []string
		for _, part := range message.Parts {
			if _, tagged := part.Metadata[core.MetaTag]; !tagged && part.Kind == models.ContentKindText && strings.TrimSpace(part.Text) != "" {
				parts = append(parts, part.Text)
			}
		}
		if text := oneLine(strings.Join(parts, " ")); text != "" {
			out = append(out, text)
		}
	}
	return out
}

// toolCounts writes a Segment's tool call lines as a count by tool.
func toolCounts(lines []core.ToolCallLine) string {
	counts := map[string]int{}
	total := 0
	for _, line := range lines {
		n := max(line.Count, 1)
		counts[line.ToolID] += n
		total += n
	}
	if total == 0 {
		return ""
	}
	names := make([]string, 0, len(counts))
	for name := range counts {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if counts[names[i]] != counts[names[j]] {
			return counts[names[i]] > counts[names[j]]
		}
		return names[i] < names[j]
	})
	shown := names[:min(len(names), digestToolsPerLine)]
	parts := make([]string, len(shown))
	for i, name := range shown {
		parts[i] = fmt.Sprintf("%s ×%d", name, counts[name])
	}
	if len(names) > len(shown) {
		parts = append(parts, "…")
	}
	return fmt.Sprintf("%d tool calls: %s", total, strings.Join(parts, ", "))
}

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

// clip cuts s at limit characters with an ellipsis.
func clip(s string, limit int) string {
	if runes := []rune(s); len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return s
}

// withoutHeading returns a Recap on one line, without the `## ` headings.
func withoutHeading(recap string) string {
	var kept []string
	for line := range strings.SplitSeq(recap, "\n") {
		if strings.HasPrefix(line, "## ") {
			continue
		}
		kept = append(kept, strings.TrimPrefix(strings.TrimSpace(line), "- "))
	}
	return oneLine(strings.Join(kept, " "))
}
