package compaction

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

const (
	// foundLinesPerText is how many lines one Message or Tool Result gives a
	// search, so one long log does not fill the answer.
	foundLinesPerText = 5
	// foundLineBytes is how much of a line a search shows, around what it found.
	foundLineBytes = 300
	// openingBytes is how much of the start of a line a search shows before a
	// distant hit, to tell which line it is.
	openingBytes = 48
)

// findText searches the originals of one Segment, or of every Segment the
// Context stands for, for in.Find. Each line it returns names the Segment and
// the ref that reads the whole.
func (r ReadBack) findText(ctx context.Context, in readSegmentInput) (string, error) {
	numbers := []int{in.Segment}
	if in.Segment == 0 {
		segments, listed := r.segments()
		if !listed {
			return "", readErrorf("name a segment to search; this conversation does not list them")
		}
		numbers = numbersOf(segments)
		if len(numbers) == 0 {
			return "There are no closed segments in this conversation yet.", nil
		}
	}
	body, err := r.foundText(ctx, numbers, in.Find)
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("%q", in.Find)
	return r.page(frame{name: name, head: bodyHead("Search for", name, body), more: func(next int) string {
		return r.words().search(readSegmentInput{Segment: in.Segment, Find: in.Find, Page: next})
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

// findInSegment returns the lines of one Segment's originals that hold want, and
// whether the originals are all there.
func (r ReadBack) findInSegment(ctx context.Context, number int, want string) (lines []string, complete bool, err error) {
	if _, err := r.placeOf(number); err != nil {
		return nil, false, err
	}
	messages, complete, err := r.readOriginals(ctx, number)
	if err != nil {
		return nil, false, err
	}
	for _, message := range messages {
		whole, err := r.whole(ctx, message)
		if errors.Is(err, ErrRemoved) || errors.Is(err, ErrNoOriginal) {
			// Its preview is left to search.
			whole, complete = message, false
		} else if err != nil {
			return nil, false, readErrorf("segment %d could not be read", number)
		}
		lines = append(lines, foundIn(number, whole, want)...)
	}
	return lines, complete, nil
}

// whole is message with its full text, which a spill may have left a preview of.
func (r ReadBack) whole(ctx context.Context, message models.Message) (models.Message, error) {
	if !isSpilled(message) {
		return message, nil
	}
	if reader, ok := r.Originals.(spillReader); ok {
		return reader.whole(ctx, message)
	}
	return r.Originals.Ref(ctx, ref.Result(string(message.ToolResult.CallID)))
}

// foundIn returns the lines of a Message that hold want, which is in lower
// case, each after its Segment, whose words they are and their ref.
func foundIn(number int, message models.Message, want string) []string {
	if result := message.ToolResult; result != nil {
		return foundLines(number, want, ref.Result(string(result.CallID)), said{"tool", toolResultText(message)})
	}
	parts := make([]said, len(message.Parts))
	for i, part := range message.Parts {
		parts[i] = said{messageLabel(message, part), textOfPart(part)}
	}
	out := foundLines(number, want, ref.Message(string(message.ID)), parts...)
	for _, call := range message.ToolCalls {
		words := said{"call " + toolLabel(call.ToolID, string(call.ID)), argsLine(call.Arguments)}
		out = append(out, foundLines(number, want, ref.Result(string(call.ID)), words)...)
	}
	return out
}

// said is a text and whose words it is.
type said struct{ label, body string }

// foundLines returns the lines that hold want of the texts that the ref from
// reads whole, foundLinesPerText of them at most.
func foundLines(number int, want string, from ref.Ref, texts ...said) []string {
	var out []string
	for _, words := range texts {
		for line := range strings.Lines(words.body) {
			line = strings.TrimSpace(line)
			at := strings.Index(strings.ToLower(line), want)
			if at < 0 {
				continue
			}
			if len(out) == foundLinesPerText {
				return append(out, fmt.Sprintf("segment %d [%s] more lines in %s", number, words.label, from))
			}
			snippet := around(line, at, len(want))
			out = append(out, fmt.Sprintf("segment %d [%s] %s: %s", number, words.label, from, escapeLine(snippet)))
		}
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
		return text.Prefix(line[start:start+width], foundLineBytes)
	}
	opening := topicStart(line, min(openingBytes, room-width))
	window := room - len(opening)
	from := min(start-(window-width)/2, len(line)-window)
	if from <= len(opening)+len("…") {
		return text.Prefix(line, foundLineBytes-len("…")) + "…"
	}
	for from < start && !utf8.RuneStart(line[from]) {
		from++
	}
	hit := text.Prefix(line[from:], window)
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
