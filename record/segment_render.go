package record

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/ref"
)

// renderLine writes a tool call as one line. The arguments are quoted as text
// inside <tool_calls>, so they pass through EscapeTags: an argument holding
// the end of the tag could end the block early.
func renderLine(line callLine, loc *time.Location) string {
	clock := "--:--"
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
// one for each call it counts. The refs are only rendered: a Segment's data
// (gotato.ToolCallLine) is unchanged.
type callLine struct {
	gotato.ToolCallLine
	refs []string
}

// refPartOf is the part that ends a kept user Message or final reply in a
// Segment: its ref, on a line of its own, `ref msg:<id>`. It is empty for a
// Message with no ID that can stand in a ref.
func refPartOf(number int, id models.MessageID) []models.ContentPart {
	if !ref.Safe(string(id)) {
		return nil
	}
	return []models.ContentPart{taggedPart(gotato.TagSegment, numberAttr(number), "ref "+ref.Message(string(id)).String())}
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
	text = oneLine(text)
	if runes := []rune(text); len(runes) > limit {
		text = string(runes[:limit]) + "…"
	}
	return text
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// limitLines keeps the first limit lines of the Segment's tool call blocks
// and counts the calls past them by tool name, on one line at the end of the
// last block that shows a call.
func limitLines(items []item, limit int) {
	shown := 0
	last := -1
	over := map[string]int{}
	for i := range items {
		if !items[i].isCalls {
			continue
		}
		keep := capLines(items[i].lines, limit-shown, over)
		shown += len(keep)
		items[i].lines = keep
		if len(keep) > 0 {
			last = i
		}
	}
	if len(over) == 0 || last < 0 {
		return
	}
	items[last].overflow = overflowLine(over)
}

// capLines keeps the first room of lines and counts the rest in over, by tool
// name.
func capLines(lines []callLine, room int, over map[string]int) []callLine {
	if len(lines) <= room {
		return lines
	}
	keep := lines[:max(room, 0)]
	for _, line := range lines[len(keep):] {
		over[line.ToolID] += max(line.Count, 1)
	}
	return keep
}

// overflowLine counts the calls past the cap of a Segment's tool call lines,
// over, by tool name.
func overflowLine(over map[string]int) string {
	names := make([]string, 0, len(over))
	for name := range over {
		names = append(names, name)
	}
	sort.Strings(names)
	counts := make([]string, 0, len(names))
	total := 0
	for _, name := range names {
		counts = append(counts, fmt.Sprintf("%s ×%d", text.EscapeTags(oneLine(name)), over[name]))
		total += over[name]
	}
	return fmt.Sprintf("… %d more calls: %s", total, strings.Join(counts, ", "))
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
		Metadata: map[string]string{gotato.MetaTag: tag},
	}
}

func numberAttr(number int) [][2]string { return [][2]string{{"n", fmt.Sprint(number)}} }

// item is one piece of a Segment, in order: a user Message, a final reply, or
// a block of tool call lines.
type item struct {
	isCalls  bool
	role     models.Role
	parts    []models.ContentPart
	lines    []callLine
	overflow string
}

// statusUnanswered is the status of a call the closed Messages hold no result
// for.
const statusUnanswered models.ToolResultStatus = "unanswered"

// numbersOf lists the numbers the Segments stand for, oldest first.
func numbersOf(segments []gotato.Segment) []int {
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
