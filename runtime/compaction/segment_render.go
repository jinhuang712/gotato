package compaction

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// noClock is the time of a tool call line whose time is not known.
const noClock = "--:--"

// renderLine writes a tool call as one line. The arguments are quoted as text
// inside <tool_calls>, so they pass through EscapeTags: an argument holding
// the end of the tag could end the block early.
func renderLine(line callLine, loc *time.Location) string {
	clock := noClock
	if !line.At.IsZero() {
		clock = line.At.In(loc).Format("15:04")
	}
	outcome := "ok"
	switch {
	case line.Status == statusUnanswered:
		outcome = string(statusUnanswered)
	case line.Code != "":
		outcome = "error " + text.EscapeTags(oneLine(line.Code))
	}
	out := clock + " " + text.EscapeTags(oneLine(line.ToolID))
	if line.ToolCallRecap != "" {
		out += " " + text.EscapeTags(line.ToolCallRecap)
	}
	if line.Args != "" {
		out += " " + text.EscapeTags(line.Args)
	}
	out += " → " + outcome
	if line.Count > 1 {
		out += fmt.Sprintf(" ×%d", line.Count)
	}
	if len(line.refs) > 0 {
		out += " [" + strings.Join(line.refs, " ") + "]"
	}
	return out
}

// callLine is a tool call line with the refs of the Tool Results it stands for,
// one for each call it counts, and whether the Segment writes it out. The refs
// are only rendered: a Segment's data (core.ToolCallLine) does not hold them.
type callLine struct {
	core.ToolCallLine
	refs  []string
	shown bool
}

// metaRef is the ContentPart.Metadata key that holds the ref of what a Part of a
// Segment stands for: a reply it keeps, a Message it folded or a group of tool
// calls. The next merge reads it, and it is not sent.
const metaRef = "gotato.ref"

// metaToolCallRecaps is the ContentPart.Metadata key that marks a Part of a
// Segment that writes a group of tool calls showing the tool call recap of one
// at least. A Segment out of room and a merge keep such a group before the
// user's words, so what the calls were for outlasts them. It is not sent.
const metaToolCallRecaps = "gotato.tool_call_recaps"

// withToolCallRecaps returns part marked as a group of tool calls that shows
// a tool call recap.
func withToolCallRecaps(part models.ContentPart) models.ContentPart {
	meta := maps.Clone(part.Metadata)
	if meta == nil {
		meta = map[string]string{}
	}
	meta[metaToolCallRecaps] = "true"
	part.Metadata = meta
	return part
}

// showsToolCallRecap reports whether part is a group of tool calls that shows
// a tool call recap.
func showsToolCallRecap(part models.ContentPart) bool { return part.Metadata[metaToolCallRecaps] != "" }

// withRef returns part with the ref of what it stands for.
func withRef(part models.ContentPart, r ref.Ref) models.ContentPart {
	meta := maps.Clone(part.Metadata)
	if meta == nil {
		meta = map[string]string{}
	}
	meta[metaRef] = r.String()
	part.Metadata = meta
	return part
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

// toolsCalled lists the loaded Tools (qualified IDs) the Messages call, in the
// order they were loaded.
func toolsCalled(messages []models.Message, loaded []string) []string {
	var out []string
	for _, id := range loaded {
		for _, message := range messages {
			if slices.ContainsFunc(message.ToolCalls, func(call models.ToolCall) bool { return call.ToolID == id }) {
				out = append(out, id)
				break
			}
		}
	}
	return out
}

// cutArgs returns a call's arguments as compact JSON on one line, cut at
// limit characters.
func cutArgs(arguments []byte, limit int) string {
	text := string(arguments)
	var buf bytes.Buffer
	if json.Compact(&buf, arguments) == nil {
		text = buf.String()
	}
	return cutLine(text, limit)
}

// cutLine returns s on one line, cut at limit characters.
func cutLine(s string, limit int) string {
	s = oneLine(s)
	if runes := []rune(s); len(runes) > limit {
		s = string(runes[:limit]) + "…"
	}
	return s
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// showNewest marks the newest limit lines that style writes of the Segment's
// groups of tool calls as shown, as far as they fit in room bytes: the newest
// say where the work stands.
func showNewest(items []item, limit, room int, loc *time.Location, style lineStyle) {
	for _, it := range slices.Backward(items) {
		for j := len(it.lines) - 1; j >= 0; j-- {
			line, ok := style(it.lines[j], loc)
			if !ok {
				continue
			}
			room -= len(line) + 1
			if limit == 0 || room < 0 {
				return
			}
			limit--
			it.lines[j].shown = true
		}
	}
}

// cutRunes returns the first n bytes of s, less a rune cut in half.
func cutRunes(s string, n int) string {
	if n >= len(s) {
		return s
	}
	n = max(n, 0)
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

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
	text := fmt.Sprintf("[%s: %d bytes]", kind, len(part.Data))
	if name != "" {
		text = fmt.Sprintf("[%s: %s, %d bytes]", kind, oneLine(name), len(part.Data))
	}
	return models.ContentPart{Kind: models.ContentKindText, Text: text}
}

func isText(part models.ContentPart) bool {
	return part.Kind == models.ContentKindText || part.Kind == models.ContentKindJSON
}

// taggedPart is a Part of tagged text the system wrote, marked MetaTag.
// The tag, its attributes in the order given, and its text on lines of their
// own.
func taggedPart(tag string, attrs [][2]string, text string) models.ContentPart {
	var b strings.Builder
	b.WriteString("<")
	b.WriteString(tag)
	for _, attr := range attrs {
		fmt.Fprintf(&b, " %s=\"%s\"", attr[0], strings.ReplaceAll(attr[1], `"`, "&quot;"))
	}
	fmt.Fprintf(&b, ">\n%s\n</%s>", text, tag)
	return models.ContentPart{
		Kind:     models.ContentKindText,
		Text:     b.String(),
		Metadata: map[string]string{core.MetaTag: tag},
	}
}

func numberAttr(number int) [][2]string { return [][2]string{{"n", fmt.Sprint(number)}} }

// item is one piece of a Segment, in order: a user Message, a final reply, or
// a group of tool call lines, of which those shown are written out.
type item struct {
	isCalls bool
	role    models.Role
	parts   []models.ContentPart
	lines   []callLine
}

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
			parts = append(parts, fmt.Sprint(numbers[i]))
		}
		i = j + 1
	}
	return strings.Join(parts, ",")
}
