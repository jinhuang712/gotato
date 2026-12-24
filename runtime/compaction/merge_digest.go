package compaction

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/text"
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
	name += digestSpan(segment, loc)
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
	zone := zoneOf(loc)
	lines := make([]string, 0, len(segments))
	for _, segment := range segments {
		lines = append(lines, digestLine(segment, zone))
	}
	const heading = headingMark + headingHappened + "\n"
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
	return text.Prefix(b.String(), digestMaxBytes+digestNoteBytes)
}

func digestLine(segment core.Segment, loc *time.Location) string {
	label := "Segment " + rangeLabel(segment.Numbers())
	if len(segment.Numbers()) > 1 {
		label = "Segments " + rangeLabel(segment.Numbers()) + " (merged earlier)"
	}
	line := "- " + label + digestSpan(segment, loc) + ":"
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

// minuteLayout writes the times a digest and an ask for a Recap show.
const minuteLayout = "2006-01-02 15:04"

// digestSpan writes, after a comma, the times a Segment covers, as far as they
// are known.
func digestSpan(segment core.Segment, loc *time.Location) string {
	if segment.From.IsZero() {
		return ""
	}
	span := ", " + segment.From.In(loc).Format(minuteLayout)
	if !segment.To.IsZero() {
		span += " to " + segment.To.In(loc).Format(minuteLayout)
	}
	return span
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
		if said := untagged(message); said != "" {
			out = append(out, said)
		}
	}
	return out
}

// untagged is the text of a Message in one line, without the Parts that a tag
// marks as somebody else's.
func untagged(message models.Message) string {
	var parts []string
	for _, part := range message.Parts {
		if _, tagged := part.Metadata[core.MetaTag]; !tagged && part.Kind == models.ContentKindText {
			parts = append(parts, part.Text)
		}
	}
	return oneLine(strings.Join(parts, " "))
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
	names := slices.SortedFunc(maps.Keys(counts), func(a, b string) int {
		return cmp.Or(cmp.Compare(counts[b], counts[a]), cmp.Compare(a, b))
	})
	shown := names[:min(len(names), digestToolsPerLine)]
	parts := make([]string, 0, len(shown)+1)
	for _, name := range shown {
		parts = append(parts, fmt.Sprintf("%s ×%d", name, counts[name]))
	}
	if len(names) > len(shown) {
		parts = append(parts, "…")
	}
	return fmt.Sprintf("%d tool calls: %s", total, strings.Join(parts, ", "))
}

// withoutHeading returns a Recap on one line, without the `## ` headings.
func withoutHeading(recap string) string {
	var kept []string
	for line := range strings.SplitSeq(recap, "\n") {
		if strings.HasPrefix(line, headingMark) {
			continue
		}
		kept = append(kept, strings.TrimPrefix(strings.TrimSpace(line), "- "))
	}
	return oneLine(strings.Join(kept, " "))
}
