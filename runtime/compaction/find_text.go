package compaction

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/models"
)

const (
	// foundLinesPerText is how many lines one Message or Tool Result gives a
	// search, so one long log does not fill the answer.
	foundLinesPerText = 5
	// foundLineBytes is how much of a line a search shows, around what it found.
	foundLineBytes = 300
)

// findText searches the originals of one Segment, or of every Segment the
// Context stands for, for in.Find. Each line it returns names the Segment and
// the ref that reads the whole.
func (r ReadBack) findText(ctx context.Context, in readSegmentInput) (string, error) {
	numbers := []int{in.Segment}
	if in.Segment == 0 {
		segments, listed := r.segments()
		numbers = numbersOf(segments)
		if listed && len(numbers) == 0 {
			return "There are no closed segments in this conversation yet.", nil
		}
	}
	body, err := r.foundText(ctx, numbers, in.Find)
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("%q", in.Find)
	return r.page(frame{name: name, head: bodyHead("Search for", name, body), more: func(next int) string {
		return r.searchCall(in, next)
	}}, in.Page, linesOf(body))
}

// foundText is what a search for find in the Segments numbered numbers answers:
// the lines it found, and whether some originals are gone.
func (r ReadBack) foundText(ctx context.Context, numbers []int, find string) (string, error) {
	var lines []string
	gone := false
	want := strings.ToLower(strings.TrimSpace(find))
	for _, number := range numbers {
		found, complete, err := r.findInSegment(ctx, number, want)
		if err != nil {
			return "", err
		}
		gone = gone || !complete
		lines = append(lines, found...)
	}
	body := strings.Join(lines, "\n")
	if len(lines) == 0 {
		body = "No line of the segments holds it."
	}
	if gone {
		body += "\nSome messages were removed from the Record and could not be searched."
	}
	return body, nil
}

// searchCall writes the call that reads the page next of the search in.
func (r ReadBack) searchCall(in readSegmentInput, next int) string {
	if r.ThroughCall {
		return throughCall(ref.ReadSegment, readSegmentInput{Segment: in.Segment, Find: in.Find, Page: next})
	}
	where := ""
	if in.Segment != 0 {
		where = fmt.Sprintf(", segment=%d", in.Segment)
	}
	return fmt.Sprintf("%s(find=%q%s, page=%d)", ref.ReadSegment, in.Find, where, next)
}

// findInSegment returns the lines of one Segment's originals that hold want, and
// whether the originals are all there.
func (r ReadBack) findInSegment(ctx context.Context, number int, want string) (lines []string, complete bool, err error) {
	if _, err := r.findRef(number); err != nil {
		return nil, false, err
	}
	messages, complete, err := r.readOriginals(ctx, number)
	for _, message := range messages {
		lines = append(lines, foundIn(number, message, want)...)
	}
	return lines, complete, err
}

// foundIn returns the lines of a Message that hold want, which is in lower
// case, each after its Segment, whose words they are and their ref.
func foundIn(number int, message models.Message, want string) []string {
	var out []string
	add := func(label string, from ref.Ref, body string) {
		found := 0
		for line := range strings.Lines(body) {
			line = strings.TrimSpace(line)
			at := strings.Index(strings.ToLower(line), want)
			if at < 0 {
				continue
			}
			if found++; found > foundLinesPerText {
				out = append(out, fmt.Sprintf("segment %d [%s] more lines in %s", number, label, from))
				return
			}
			snippet := around(line, at, len(want))
			out = append(out, fmt.Sprintf("segment %d [%s] %s: %s", number, label, from, escapeLine(snippet)))
		}
	}
	if result := message.ToolResult; result != nil {
		add("tool", ref.Result(string(result.CallID)), toolResultText(message))
		return out
	}
	var text []string
	for _, part := range message.Parts {
		text = append(text, textOfPart(part))
	}
	add(string(message.Role), ref.Message(string(message.ID)), strings.Join(text, "\n"))
	for _, call := range message.ToolCalls {
		add("call "+toolLabel(call.ToolID, string(call.ID)), ref.Result(string(call.ID)), cutArgsFull(call.Arguments))
	}
	return out
}

// around keeps a short opening to identify a distant hit. Both ellipses
// come out of the same byte allowance, before escaping for display.
func around(raw string, at, size int) string {
	line := oneLine(raw)
	if len(line) <= foundLineBytes {
		return line
	}
	const openingBytes = 48
	const room = foundLineBytes - 2*len("…")
	start := originalOffset(raw, at)
	width := originalOffset(raw[start:], size)
	if len(line) != len(raw) {
		// Map the selected occurrence through whitespace folding. A second
		// search could pick an earlier line fragment that only now matches.
		end := start + width
		width = len(oneLine(raw[start:end]))
		start = len(oneLine(raw[:end])) - width
	}
	if width >= room {
		return cutRunes(line[start:start+width], foundLineBytes)
	}
	opening := topicStart(line, min(openingBytes, room-width))
	window := room - len(opening)
	from := min(start-(window-width)/2, len(line)-window)
	if from <= len(opening)+len("…") {
		return cutRunes(line, foundLineBytes-len("…")) + "…"
	}
	for from < start && !utf8.RuneStart(line[from]) {
		from++
	}
	hit := cutRunes(line[from:], window)
	if from+len(hit) < len(line) {
		hit += "…"
	}
	return opening + "…" + hit
}

// originalOffset maps a byte position in strings.ToLower(s) back to s.
// A lower-case rune can take a different number of bytes.
func originalOffset(s string, lowerBytes int) int {
	for i, r := range s {
		if lowerBytes == 0 {
			return i
		}
		lowerBytes -= utf8.RuneLen(unicode.ToLower(r))
	}
	return len(s)
}
