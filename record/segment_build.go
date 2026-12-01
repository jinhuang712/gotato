package record

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/ref"
)

// The defaults of a Segment built by code (FEATURES.md → F5.1.3).
const (
	// defaultMessageTokens is how long a user Message or a final reply may be
	// in a Segment before it is cut, in estimated tokens (bytes ÷ 4).
	defaultMessageTokens = 2000
	// defaultToolLines is how many tool call lines a Segment shows before it
	// counts the rest by tool name.
	defaultToolLines = 100
	// defaultArgChars is how many characters of a tool call's arguments a
	// line quotes.
	defaultArgChars = 200
	// defaultTailTokens is the most the kept tail holds when a compaction
	// names no KeepMessages and no TailTokens.
	defaultTailTokens = 20000
)

// SegmentSettings are the settings of a Segment built by code (CodeSegments).
// A zero value takes the default.
type SegmentSettings struct {
	// MessageTokens is the most a user Message or a final reply keeps, in
	// estimated tokens (bytes ÷ 4); the rest is cut, and a line says so.
	MessageTokens int
	// ToolLines is how many tool call lines a Segment shows; the calls past
	// it are counted by tool name.
	ToolLines int
	// ArgChars is how many characters of a call's arguments a line quotes.
	ArgChars int
}

func orDefault(value, fallback int) int {
	if value <= 0 {
		return fallback
	}
	return value
}

// CodeSegments is the default Builder (decision 033, with the refs of 043): the
// Segment shows the user's Messages and each Run's final reply word for word,
// cut at SegmentSettings.MessageTokens; one line per tool call, counted by tool
// past SegmentSettings.ToolLines; and the Notices a service wrote. It leaves out
// tool results, a Run's other text and reasoning, and names what it leaves out
// by a ref (package ref), so the original stays readable. The model writes only
// the Recap, which the frame appends.
type CodeSegments struct {
	SegmentSettings
}

// Build implements Builder. It renders the closed Messages as Segment
// info.Number. The Record freezes the rendered Messages when it closes the
// Segment, so every instance sends the same bytes.
func (c CodeSegments) Build(closed []models.Message, info SegmentInfo) (gotato.Segment, error) {
	loc := info.Location
	if loc == nil {
		loc = time.UTC
	}
	number := info.Number
	segment := gotato.Segment{Number: number, From: info.From, To: info.To}

	position := info.Position
	if position == nil {
		position = func(models.MessageID) (gotato.MessagePosition, bool) { return gotato.MessagePosition{}, false }
	}
	items := collect(closed, c.SegmentSettings, number, position)
	limitLines(items, orDefault(c.ToolLines, defaultToolLines))
	for _, it := range items {
		for _, line := range it.lines {
			segment.ToolCalls = append(segment.ToolCalls, line.ToolCallLine)
		}
	}

	var out messageList
	out.add(models.RoleUser, taggedPart(gotato.TagSegment, headerAttrs(number, segment, loc), headerText(info)))
	for _, it := range items {
		if !it.isCalls {
			out.add(it.role, it.parts...)
			continue
		}
		if len(it.lines) == 0 && it.overflow == "" {
			continue
		}
		out.add(models.RoleAssistant, taggedPart(gotato.TagToolCalls, nil, callsText(it, loc)))
	}
	segment.Messages = out.messages
	return segment, nil
}

// callsText writes an item of tool call lines, with the line that counts the
// calls past the cap, if any.
func callsText(it item, loc *time.Location) string {
	text := make([]string, 0, len(it.lines)+1)
	for _, line := range it.lines {
		text = append(text, renderLine(line, loc))
	}
	if it.overflow != "" {
		text = append(text, it.overflow)
	}
	return strings.Join(text, "\n")
}

// stamps reads from the positions of the closed Messages when the stretch
// began and ended, and the range of Entries it covers: what the frame stamps
// on a Segment, so every Segment is readable back by its number.
func stamps(closed []models.Message, position func(models.MessageID) (gotato.MessagePosition, bool)) (from, to time.Time, source gotato.SegmentSource) {
	var first, last gotato.MessagePosition
	for _, message := range closed {
		p, ok := position(message.ID)
		if !ok {
			continue
		}
		from, to = widenTimes(from, to, p.Time)
		first, last = widenEntries(first, last, p)
	}
	return from, to, gotato.SegmentSource{FromNumber: first.Number, ToNumber: last.Number}
}

// widenTimes widens the stretch from..to to take in at, when at is set.
func widenTimes(from, to, at time.Time) (time.Time, time.Time) {
	if at.IsZero() {
		return from, to
	}
	if from.IsZero() || at.Before(from) {
		from = at.UTC()
	}
	if at.After(to) {
		to = at.UTC()
	}
	return from, to
}

// widenEntries widens the range of Entries first..last to take in p, when p
// has an Entry number.
func widenEntries(first, last, p gotato.MessagePosition) (gotato.MessagePosition, gotato.MessagePosition) {
	if p.Number <= 0 {
		return first, last
	}
	if first.Number == 0 || p.Number < first.Number {
		first = p
	}
	if p.Number > last.Number {
		last = p
	}
	return first, last
}

// messageList builds Messages, joining a Part to the last Message when it has
// the same role, so user and assistant still take turns.
type messageList struct {
	messages []models.Message
}

func (l *messageList) add(role models.Role, parts ...models.ContentPart) {
	if n := len(l.messages); n > 0 && l.messages[n-1].Role == role {
		l.messages[n-1].Parts = append(l.messages[n-1].Parts, parts...)
		return
	}
	l.messages = append(l.messages, models.Message{Role: role, Parts: slices.Clone(parts)})
}

func headerAttrs(number int, segment gotato.Segment, loc *time.Location) [][2]string {
	attrs := numberAttr(number)
	if !segment.From.IsZero() {
		attrs = append(attrs, [2]string{"from", segment.From.In(loc).Format(time.RFC3339)})
	}
	if !segment.To.IsZero() {
		attrs = append(attrs, [2]string{"to", segment.To.In(loc).Format(time.RFC3339)})
	}
	return attrs
}

// headerText is the text of the header of Segment info.Number, worded by
// whether a Recap ends it.
func headerText(info SegmentInfo) string {
	number := info.Number
	upTo := "The messages are word for word"
	if info.Recap != "" {
		upTo = fmt.Sprintf("The messages up to recap %d are word for word", number)
	}
	return fmt.Sprintf("Segment %d. %s; reasoning,\nintermediate steps and tool results were left out. read_segment(%d) returns\nthe segment in full; read_result(ref) returns one tool result or message by its ref.", number, upTo, number)
}

// collect walks the closed Messages in order and returns what a Segment keeps
// of them.
func collect(closed []models.Message, settings SegmentSettings, number int, position func(models.MessageID) (gotato.MessagePosition, bool)) []item {
	c := collector{
		results:  resultsByCall(closed),
		argChars: orDefault(settings.ArgChars, defaultArgChars),
		limit:    orDefault(settings.MessageTokens, defaultMessageTokens),
		number:   number,
		position: position,
	}
	final := finalReplies(closed)
	for i, message := range closed {
		switch message.Role {
		case models.RoleUser:
			c.flush()
			c.keep(models.RoleUser, message)
		case models.RoleNotice:
			c.notice(message)
		case models.RoleAssistant:
			c.calls(message)
			if final[i] {
				c.flush()
				c.keep(models.RoleAssistant, message)
			}
		}
	}
	c.flush()
	return c.items
}

// collector holds what collect has kept so far, and the tool call lines not
// yet written as an item.
type collector struct {
	results  map[models.ToolCallID]*models.ToolResult
	argChars int
	limit    int
	number   int
	position func(models.MessageID) (gotato.MessagePosition, bool)
	items    []item
	pending  []callLine
}

// resultsByCall maps each tool call's ID to its result among messages.
func resultsByCall(messages []models.Message) map[models.ToolCallID]*models.ToolResult {
	results := map[models.ToolCallID]*models.ToolResult{}
	for i := range messages {
		if r := messages[i].ToolResult; r != nil {
			results[r.CallID] = r
		}
	}
	return results
}

// flush writes the pending tool call lines as one item.
func (c *collector) flush() {
	if len(c.pending) > 0 {
		c.items = append(c.items, item{isCalls: true, lines: c.pending})
		c.pending = nil
	}
}

// keep writes the kept Parts of a Message as an item of role, with the ref of
// the Message, when any are left.
func (c *collector) keep(role models.Role, message models.Message) {
	if parts := keptParts(message.Parts, c.limit, c.number); len(parts) > 0 {
		c.items = append(c.items, item{role: role, parts: append(parts, refPartOf(c.number, message.ID)...)})
	}
}

// notice writes a service's notice as a user item.
func (c *collector) notice(message models.Message) {
	// Gotato's own notices mattered only at the time: the Recap covers
	// them. A service's stays word for word, because Gotato cannot tell
	// whether it still applies.
	if message.Notice == nil || message.Notice.Source != models.NoticeSourceService {
		return
	}
	c.flush()
	if parts := keptParts(message.Parts, c.limit, c.number); len(parts) > 0 {
		c.items = append(c.items, item{role: models.RoleUser, parts: []models.ContentPart{noticePart(message.Notice.Kind, parts)}})
	}
}

// calls adds a line for each tool call of an assistant Message, counting a
// call the same as the one before it on that line.
func (c *collector) calls(message models.Message) {
	var at time.Time
	if p, ok := c.position(message.ID); ok {
		at = p.Time.UTC()
	}
	for _, call := range message.ToolCalls {
		line := c.callLine(call, at)
		var refs []string
		if ref.Safe(string(call.ID)) {
			refs = []string{ref.Result(string(call.ID)).String()}
		}
		if n := len(c.pending); n > 0 && sameCall(c.pending[n-1].ToolCallLine, line) {
			c.pending[n-1].Count = max(c.pending[n-1].Count, 1) + 1
			c.pending[n-1].refs = append(c.pending[n-1].refs, refs...)
			continue
		}
		c.pending = append(c.pending, callLine{ToolCallLine: line, refs: refs})
	}
}

// callLine is the line of one tool call, with the status of its result.
func (c *collector) callLine(call models.ToolCall, at time.Time) gotato.ToolCallLine {
	line := gotato.ToolCallLine{At: at, ToolID: call.ToolID, Args: cutArgs(call.Arguments, c.argChars), Status: statusUnanswered}
	if r := c.results[call.ID]; r != nil {
		line.Status = r.Status
		if r.Status != models.ToolResultStatusOK {
			line.Code = string(r.Status)
		}
	}
	return line
}

func sameCall(a, b gotato.ToolCallLine) bool {
	return a.ToolID == b.ToolID && a.Args == b.Args && a.Status == b.Status && a.Code == b.Code
}

// noticePart is a service's notice as a Segment keeps it: its kind and its
// text, with the text escaped like any other.
func noticePart(kind string, parts []models.ContentPart) models.ContentPart {
	var body strings.Builder
	for _, part := range parts {
		if isText(part) {
			body.WriteString(part.Text)
		}
	}
	return taggedPart(gotato.TagNotice, [][2]string{{"kind", text.EscapeTags(kind)}}, text.EscapeTags(body.String()))
}

// finalReplies marks each Run's final reply: its last assistant Message
// without tool calls that has text. A Message with no Run ID is grouped with
// the Messages after the user Message before it.
func finalReplies(messages []models.Message) map[int]bool {
	groups := make([]string, len(messages))
	anon := 0
	for i, message := range messages {
		if message.Role == models.RoleUser && message.RunID == "" {
			anon++
		}
		if message.RunID != "" {
			groups[i] = "run:" + string(message.RunID)
		} else {
			groups[i] = fmt.Sprintf("anon:%d", anon)
		}
	}
	return lastPerGroup(messages, groups)
}

// lastPerGroup marks, for each group of groups, the last of messages in it that
// is a reply without tool calls that has text and was not cut off.
func lastPerGroup(messages []models.Message, groups []string) map[int]bool {
	final := map[int]bool{}
	seen := map[string]bool{}
	for i, message := range slices.Backward(messages) {
		if message.Role != models.RoleAssistant || len(message.ToolCalls) > 0 || message.StopReason == models.StopReasonCutOff || strings.TrimSpace(models.TextOf(message)) == "" {
			continue
		}
		if !seen[groups[i]] {
			seen[groups[i]] = true
			final[i] = true
		}
	}
	return final
}

// keptParts keeps the text of a Message word for word, cut at limit tokens
// with a line that says so, and stands an image or a file in with a
// placeholder. Reasoning is left out.
func keptParts(parts []models.ContentPart, limit, number int) []models.ContentPart {
	budget := limit * bytesPerToken
	out, cut := cutParts(parts, budget)
	if cut {
		out = append(out, taggedPart(gotato.TagSegment, numberAttr(number),
			fmt.Sprintf("This message was cut after %d of %d bytes (%d tokens). read_segment(%d) returns the rest.", budget, textBytes(parts), limit, number)))
	}
	return out
}

// textBytes is the size of the text Parts of parts, in bytes.
func textBytes(parts []models.ContentPart) int {
	total := 0
	for _, part := range parts {
		if isText(part) {
			total += len(part.Text)
		}
	}
	return total
}

// cutParts is keptParts without the line that says the text was cut: cut says
// it was, past budget bytes.
func cutParts(parts []models.ContentPart, budget int) (out []models.ContentPart, cut bool) {
	used := 0
	for _, part := range parts {
		switch {
		case part.Kind == models.ContentKindReasoning:
			continue
		case !isText(part):
			out = append(out, placeholder(part))
			continue
		case part.Text == "":
			continue
		}
		if used+len(part.Text) > budget {
			return append(out, models.ContentPart{Kind: part.Kind, Text: cutRunes(part.Text, budget-used)}), true
		}
		used += len(part.Text)
		out = append(out, models.ContentPart{Kind: part.Kind, Text: part.Text})
	}
	return out, false
}

// CodeSegments implements this Extension, which the compiler checks here.
var _ Builder = CodeSegments{}
