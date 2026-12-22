package compaction

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// minLinesPerPage is how many of its longest lines a page of read_segment
// holds: a longer line is cut at the page size over it.
const minLinesPerPage = 2

// wholeArgsChars is a limit no call's arguments reach, so cutArgs keeps them
// whole.
const wholeArgsChars = 1 << 30

// readSegmentInput is the input of read_segment.
type readSegmentInput struct {
	Segment int    `json:"segment,omitempty" description:"Original segment number, e.g. 2 within 1-3. Omit with find to search all segments."`
	Find    string `json:"find,omitempty" description:"Case-insensitive text to find. Returns matching lines with refs."`
	Page    int    `json:"page,omitempty" description:"Page number, starting at 1"`
}

// segmentTool returns the read_segment tool. It reads a Segment's Messages
// back from the Originals, tool calls and tool results included, so what a
// compaction left out of the Context is still there to read, and a Segment
// that was merged stays readable by its own number. Its Effect is read, so
// every Effect cap keeps it.
//
// The result is text that carries none of the four tags: a prefix says whose
// each Message is, such as `[user]`, `[assistant]`, `[call payments.get_batch]`
// and `[tool payments.get_batch]`; a line of the text that itself starts with
// such a prefix is escaped with a backslash, and the tags in it are escaped as
// in any Tool Result, so neither a user nor a tool can speak as the assistant
// or the system in it. It is cut into pages of PageBytes. When the store no
// longer holds the Messages (the team pruned it), the result says so.
func (r ReadBack) segmentTool() models.Tool {
	tool, err := models.NewFuncTool(ref.ReadSegment,
		"Read or search original messages, tool calls and results from a compacted segment, even after a merge.",
		r.readSegment)
	if err != nil {
		panic(err)
	}
	return models.ToolWithEffect(tool, models.ToolEffectRead)
}

// segmentRef says where one Segment's originals are.
type segmentRef struct {
	number   int
	from, to time.Time
	source   core.SegmentSource
}

// refsOf lists, oldest first, every Segment the Context stands for, with
// where its Messages are: the Segments it holds, and those a merged Segment
// stands for.
func refsOf(segments []core.Segment) (refs []segmentRef, merged map[int][]int) {
	merged = map[int][]int{}
	for _, segment := range segments {
		if len(segment.Merged) == 0 {
			refs = append(refs, segmentRef{segment.Number, segment.From, segment.To, segment.Source})
			continue
		}
		merged[segment.Number] = segment.Numbers()
		for _, part := range segment.Merged {
			refs = append(refs, segmentRef{part.Number, part.From, part.To, part.Source})
		}
	}
	sort.SliceStable(refs, func(i, j int) bool { return refs[i].number < refs[j].number })
	return refs, merged
}

func (r ReadBack) readSegment(ctx context.Context, in readSegmentInput) (string, error) {
	if strings.TrimSpace(in.Find) != "" {
		return r.findText(ctx, in)
	}
	found, err := r.findRef(in.Segment)
	if err != nil {
		return "", err
	}

	messages, complete, err := r.readOriginals(ctx, in.Segment)
	if err != nil {
		return "", err
	}
	if len(messages) == 0 {
		return fmt.Sprintf("The messages of segment %d were removed from the Record, so only what the conversation keeps of it is left: its recap and its tool call lines.", in.Segment), nil
	}

	loc := r.Location
	if loc == nil {
		loc = time.UTC
	}
	head := func(page, pages int) string {
		var b strings.Builder
		writeRefHeading(&b, in.Segment, found, loc)
		fmt.Fprintf(&b, ". Its messages as they were, tool calls and tool results included; reasoning is left out. Page %d of %d.\n", page, pages)
		if !complete {
			b.WriteString("Some of this segment's messages were removed from the Record, so the first ones may be missing.\n")
		}
		return b.String()
	}
	more := func(next int) string {
		if r.ThroughCall {
			return throughCall(ref.ReadSegment, readSegmentInput{Segment: in.Segment, Page: next})
		}
		return fmt.Sprintf("%s(segment=%d, page=%d)", ref.ReadSegment, in.Segment, next)
	}
	return r.page(frame{name: fmt.Sprintf("segment %d", in.Segment), head: head, more: more}, in.Page,
		func(most int) []string { return renderOriginals(messages, most) })
}

// findRef is the Segment numbered segment among those the Context stands
// for, or the error that tells the model which numbers it can read. It is nil,
// with no error, when the Segments are not listed.
func (r ReadBack) findRef(segment int) (*segmentRef, error) {
	// With the Segments listed, a number no Segment has is answered with the
	// numbers one can read, and a merged Segment's own number with the ones it
	// stands for.
	var found *segmentRef
	segments, listed := r.segments()
	refs, merged := refsOf(segments)
	if !listed {
		return nil, nil
	}
	for i := range refs {
		if refs[i].number == segment {
			found = &refs[i]
		}
	}
	if found != nil {
		return found, nil
	}
	numbers := make([]int, len(refs))
	for i, at := range refs {
		numbers[i] = at.number
	}
	if len(numbers) == 0 {
		return nil, readErrorf("there are no closed segments in this conversation yet")
	}
	if standsFor, ok := merged[segment]; ok {
		return nil, readErrorf("segment %d is the merge of segments %s; read one of them by its own number", segment, rangeLabel(standsFor))
	}
	return nil, readErrorf("there is no segment %d in this conversation; the segments you can read are %s", segment, rangeLabel(numbers))
}

// readOriginals reads the Messages of the Segment numbered segment back from
// the Originals, and whether they are all there; none when they were removed.
func (r ReadBack) readOriginals(ctx context.Context, segment int) ([]models.Message, bool, error) {
	messages, complete, err := r.Originals.Segment(ctx, segment)
	switch {
	case errors.Is(err, ErrNoOriginal):
		return nil, false, readErrorf("there is no segment %d in this conversation", segment)
	case err != nil && !errors.Is(err, ErrRemoved):
		return nil, false, readErrorf("segment %d could not be read", segment)
	}
	return messages, complete, nil
}

// writeRefHeading writes the number of the Segment and, when found knows
// them, the times it covers.
func writeRefHeading(b *strings.Builder, segment int, found *segmentRef, loc *time.Location) {
	fmt.Fprintf(b, "Segment %d", segment)
	if found != nil && !found.from.IsZero() {
		fmt.Fprintf(b, ", %s", found.from.In(loc).Format(time.RFC3339))
		if !found.to.IsZero() {
			fmt.Fprintf(b, " to %s", found.to.In(loc).Format(time.RFC3339))
		}
	}
}

// rolePrefix matches the start of a line that looks like the prefix of a
// Message: a bracketed role (or the kind of a call or a tool result, the tag
// of a notice, or a tag word), after any backslashes an earlier escape put there.
var rolePrefix = regexp.MustCompile(`(?i)^(\\*)\[(user|assistant|system|developer|call|tool|segment|recap|page)\b[^\]\n]*\]`)

// escapeLine makes a line of someone's text safe to put after a prefix: the
// start or end of one of the four tags, and a prefix that imitates a Message's
// own, which gets a backslash in front of it.
func escapeLine(line string) string {
	line = text.EscapeTags(line)
	if rolePrefix.MatchString(line) {
		return `\` + line
	}
	return line
}

// renderOriginals writes Messages as lines with a prefix on the first line of
// each, such as `[user] text`, with the text lines after it escaped. No line is
// longer than most bytes: a longer one is cut into lines, so that a page holds
// minLinesPerPage of them.
func renderOriginals(messages []models.Message, most int) []string {
	callTool := map[models.ToolCallID]string{}
	for _, message := range messages {
		for _, call := range message.ToolCalls {
			callTool[call.ID] = call.ToolID
		}
	}
	out := originalLines{maxLine: most / minLinesPerPage, most: most}
	for _, message := range messages {
		if message.Role == models.RoleToolResult {
			out.toolResult(message, callTool)
			continue
		}
		out.message(message)
	}
	return out.lines
}

// originalLines collects the lines renderOriginals writes.
type originalLines struct {
	lines []string
	// maxLine is where a line of an original is cut, and most what no line
	// passes with its label and its escapes.
	maxLine, most int
}

// emit writes body after label, cut into lines of maxLine bytes, each escaped.
func (o *originalLines) emit(label, body string) {
	parts := text.SplitLines(body, o.maxLine)
	if len(parts) == 0 {
		o.add(label)
		return
	}
	o.add(label + " " + escapeLine(parts[0]))
	for _, part := range parts[1:] {
		o.add(escapeLine(part))
	}
}

// add keeps line, which is escaped. The escapes and the name of a tool a model
// made up can make it longer than a page holds, and then it goes on in the next.
func (o *originalLines) add(line string) {
	for len(line) > o.most {
		// [LIVENESS] bytes that are no rune would cut 0 bytes forever; take one.
		cut := max(text.Cut(line, o.most), 1)
		o.lines = append(o.lines, line[:cut])
		line = escapeLine(line[cut:])
	}
	o.lines = append(o.lines, line)
}

// toolResult writes a tool result Message under the name of the tool its call named.
func (o *originalLines) toolResult(message models.Message, callTool map[models.ToolCallID]string) {
	if message.ToolResult == nil {
		return
	}
	result := message.ToolResult
	label := "[tool " + toolLabel(callTool[result.CallID], string(result.CallID))
	if result.Status != models.ToolResultStatusOK {
		label += " " + oneLine(string(result.Status))
	}
	label += "]"
	o.emit(label, toolResultText(message))
}

// message writes each Part with text under its role, then each tool call.
func (o *originalLines) message(message models.Message) {
	for _, part := range message.Parts {
		body := textOfPart(part)
		if body == "" {
			continue
		}
		o.emit(messageLabel(message, part), body)
	}
	for _, call := range message.ToolCalls {
		o.emit("[call "+toolLabel(call.ToolID, string(call.ID))+"]", cutArgsFull(call.Arguments))
	}
}

// messageLabel is the prefix of one Part of a Message: its role, or for a
// notice the name of the tag the Context writes it in, system and its kind.
func messageLabel(message models.Message, part models.ContentPart) string {
	switch {
	case message.Role == models.RoleNotice && message.Notice != nil:
		return "[" + text.SystemTag(message.Notice.Kind) + "]"
	case message.Role == models.RoleNotice, part.Metadata[core.MetaTag] == core.TagSystem:
		return "[" + core.TagSystem + "]"
	}
	return "[" + string(message.Role) + "]"
}

// toolResultText is the text of a Tool Result Message: its Parts or legacy
// Content, followed by the error text a failed call left.
func toolResultText(message models.Message) string {
	result := message.ToolResult
	if result == nil {
		return ""
	}
	parts := message.Parts
	if len(parts) == 0 {
		parts = result.Content
	}
	var text []string
	for _, part := range parts {
		if t := textOfPart(part); t != "" {
			text = append(text, t)
		}
	}
	if result.SafeError != "" {
		text = append(text, result.SafeError)
	}
	return strings.Join(text, "\n")
}

// toolLabel is how a tool is named after a prefix: its ID with the text kept
// to one line, so the label cannot hold a line of its own.
func toolLabel(toolID, callID string) string {
	if toolID == "" {
		toolID = "call " + callID
	}
	return text.EscapeTags(strings.NewReplacer("]", ")", "\n", " ").Replace(oneLine(toolID)))
}

// textOfPart is the text of a Part, with a placeholder for an image or a file;
// reasoning has none.
func textOfPart(part models.ContentPart) string {
	switch {
	case part.Kind == models.ContentKindReasoning:
		return ""
	case isText(part):
		return part.Text
	default:
		return placeholder(part).Text
	}
}

// cutArgsFull is a call's arguments as compact JSON on one line, whole.
func cutArgsFull(arguments []byte) string {
	return cutArgs(arguments, wholeArgsChars)
}
