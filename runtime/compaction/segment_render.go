package compaction

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// noClock is the time of a tool call line whose time is not known.
const noClock = "--:--"

// renderLine writes a tool call as one line, after the time it was made.
func renderLine(line callLine, loc *time.Location) string {
	clock := noClock
	if !line.At.IsZero() {
		clock = line.At.In(loc).Format("15:04")
	}
	return clock + " " + line.words()
}

// callLine is a tool call line with the refs of the Tool Results it stands for,
// one for each call it counts, and whether the Segment writes it out. The refs
// are only rendered: a Segment's data (core.ToolCallLine) does not hold them.
type callLine struct {
	core.ToolCallLine

	refs  []string
	shown bool
}

// The ContentPart.Metadata keys that mark what a Part of a Segment is, for the
// next merge. None is sent to a model.
const (
	// metaRef holds the ref of what a Part stands for: a reply it keeps, a
	// Message it folded or a group of tool calls.
	metaRef = "gotato.ref"
	// metaToolCallRecaps marks a group of tool calls that shows the tool call
	// recap of one at least. A Segment out of room and a merge keep such a group
	// before the user's words, so what the calls were for outlasts them.
	metaToolCallRecaps = "gotato.tool_call_recaps"
	// metaFacts marks the facts a service stated. A Builder writes at most one
	// such Part in a Segment, and nothing else is taken for one: neither the
	// model's Recap nor the text of a service's notice.
	metaFacts = "gotato.segment_facts"
	// metaTopic holds how many consecutive Segments a row of a merge's index
	// covers. Their numbers come from Segment.Merged, gaps included.
	metaTopic = "gotato.segment_topic"
)

// withMeta returns part with the key of its Metadata set. part is not changed.
func withMeta(part models.ContentPart, key, value string) models.ContentPart {
	meta := maps.Clone(part.Metadata)
	if meta == nil {
		meta = map[string]string{}
	}
	meta[key] = value
	part.Metadata = meta
	return part
}

// showsToolCallRecap reports whether part is a group of tool calls that shows
// a tool call recap.
func showsToolCallRecap(part models.ContentPart) bool { return part.Metadata[metaToolCallRecaps] != "" }

// withRef returns part with the ref of what it stands for.
func withRef(part models.ContentPart, r ref.Ref) models.ContentPart {
	return withMeta(part, metaRef, r.String())
}

// words writes a tool call without its time. The arguments are quoted as text
// inside <tool_calls>, so they pass through EscapeTags: an argument holding the
// end of the tag could end the block early.
func (l callLine) words() string {
	out := text.EscapeTags(oneLine(l.ToolID))
	if l.ToolCallRecap != "" {
		out += " " + text.EscapeTags(l.ToolCallRecap)
	}
	if l.Args != "" {
		out += " " + text.EscapeTags(l.Args)
	}
	switch {
	case l.Status == statusUnanswered:
		out += " → " + string(statusUnanswered)
	case l.Code != "":
		out += " → error " + text.EscapeTags(oneLine(l.Code))
	default:
		out += " → ok"
	}
	if l.Count > 1 {
		out += fmt.Sprintf(" ×%d", l.Count)
	}
	if len(l.refs) > 0 {
		out += " [" + strings.Join(l.refs, " ") + "]"
	}
	return out
}

// refPartOf is the part that ends a kept user Message or final reply in a
// Segment: its ref, on a line of its own, `ref msg:<id>`. It is empty for a
// Message with no ID that can stand in a ref.
func refPartOf(number int, id models.MessageID) []models.ContentPart {
	if !ref.Safe(string(id)) {
		return nil
	}
	return []models.ContentPart{taggedPart(core.TagSegment, numberAttr(number), "ref "+ref.Message(string(id)).String())}
}

// argsLine returns a call's arguments as compact JSON on one line.
func argsLine(arguments []byte) string {
	var compact bytes.Buffer
	if json.Compact(&compact, arguments) == nil {
		arguments = compact.Bytes()
	}
	return oneLine(string(arguments))
}

// clip cuts s at limit characters with an ellipsis.
func clip(s string, limit int) string {
	if runes := []rune(s); len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return s
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// placeholder stands for an image or a file in a Segment: its kind, its name
// when it has one, and its size.
func placeholder(part models.ContentPart) models.ContentPart {
	kind := "file"
	if part.Kind == models.ContentKindImage && (part.MIMEType == "" || strings.HasPrefix(part.MIMEType, "image/")) {
		kind = "image"
	}
	name := part.Metadata["name"]
	if name == "" {
		name = part.Metadata["filename"]
	}
	size := fmt.Sprintf("%d bytes", len(part.Data))
	if name != "" {
		size = oneLine(name) + ", " + size
	}
	return models.ContentPart{Kind: models.ContentKindText, Text: "[" + kind + ": " + size + "]"}
}

func isText(part models.ContentPart) bool {
	return part.Kind == models.ContentKindText || part.Kind == models.ContentKindJSON
}

// taggedPart is a Part of tagged text the system wrote, marked MetaTag: the
// tag with its attributes in the order given, and body on lines of its own.
func taggedPart(tag string, attrs [][2]string, body string) models.ContentPart {
	var b strings.Builder
	b.WriteString("<")
	b.WriteString(tag)
	for _, attr := range attrs {
		fmt.Fprintf(&b, " %s=\"%s\"", attr[0], strings.ReplaceAll(attr[1], `"`, "&quot;"))
	}
	fmt.Fprintf(&b, ">\n%s\n</%s>", body, tag)
	return models.ContentPart{
		Kind:     models.ContentKindText,
		Text:     b.String(),
		Metadata: map[string]string{core.MetaTag: tag},
	}
}

func numberAttr(number int) [][2]string { return [][2]string{{"n", strconv.Itoa(number)}} }

// statusUnanswered is the status of a call the closed Messages hold no result
// for.
const statusUnanswered models.ToolResultStatus = "unanswered"

// numbersOf lists the numbers the Segments stand for, oldest first.
func numbersOf(segments []core.Segment) []int {
	var out []int
	for _, segment := range segments {
		out = append(out, segment.Numbers()...)
	}
	return out
}

// rangeLabel writes numbers as ranges, such as "1-3" or "1-3,5": the label a
// merged Segment carries in its tags.
func rangeLabel(numbers []int) string {
	var parts []string
	for i := 0; i < len(numbers); {
		j := i
		for j+1 < len(numbers) && numbers[j+1] == numbers[j]+1 {
			j++
		}
		if j > i {
			parts = append(parts, fmt.Sprintf("%d-%d", numbers[i], numbers[j]))
		} else {
			parts = append(parts, strconv.Itoa(numbers[i]))
		}
		i = j + 1
	}
	return strings.Join(parts, ",")
}
