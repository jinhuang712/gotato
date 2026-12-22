package compaction

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// The defaults of a Segment built by code (FEATURES.md → F5.1.3).
const (
	// defaultMessageTokens is how long a user Message or a final reply may be
	// in a Segment before it is folded, in estimated tokens (bytes ÷ 4).
	defaultMessageTokens = 1000
	// foldEndDivisor makes the start and the end a folded Message keeps an
	// eighth of that each.
	foldEndDivisor = 8
	// defaultToolLines is how many tool call lines a Segment shows, the
	// newest.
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
	// MessageTokens is how long a user Message or a final reply may be, in
	// estimated tokens (bytes ÷ 4), before it is folded: it keeps its start and
	// its end, and between them a line with the ref that reads it whole.
	MessageTokens int
	// ToolLines is how many tool call lines a Segment shows, the newest; the
	// calls without one are named by the ref of their group. A Segment with
	// a Recap writes a line only for a call with a tool call recap.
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
// folded past SegmentSettings.MessageTokens, the Notices a service wrote, and
// one ref for the tool calls made between two of them. It leaves out tool
// results, a Run's other text and reasoning; the refs (package ref) lead back
// to them. The model writes only the Recap, which the frame appends.
//
// Past SegmentInfo.BudgetTokens only the newest of them stay so. Before them
// the Segment keeps the user's Messages, the newest, with the refs of what is
// left out between them, as a merge does.
//
// With no Recap nothing else says what a Run did before its reply, so the
// Segment then shows the newest tool calls as a line each
// (SegmentSettings.ToolLines), and the ref of each Message. With a Recap it
// shows only the newest calls that carry a tool call recap
// (core.ToolCallRecapArgument), each by its tool call recap, so the model
// still sees what they were for.
type CodeSegments struct {
	SegmentSettings
}

// Build implements Builder. It renders the closed Messages as Segment
// info.Number. The Record freezes the rendered Messages when it closes the
// Segment, so every instance sends the same bytes.
func (c CodeSegments) Build(closed []models.Message, info SegmentInfo) (core.Segment, error) {
	return c.BuildWithFacts(closed, info, "")
}

// BuildWithFacts builds a Segment with a short account of facts a service
// observed in the closed Messages. It is kept as one escaped part, independent
// of the model's Recap. Up to a quarter of the Segment holds complete lines,
// with an omission marker when space permits. A merge takes the newest
// whole blocks that fit before groups of tool calls and the user's words.
func (c CodeSegments) BuildWithFacts(closed []models.Message, info SegmentInfo, facts string) (core.Segment, error) {
	loc := info.Location
	if loc == nil {
		loc = time.UTC
	}
	number := info.Number
	segment := core.Segment{Number: number, From: info.From, To: info.To}

	position := info.Position
	if position == nil {
		position = noPosition
	}
	items := collect(closed, c.SegmentSettings, info, position)
	for _, it := range items {
		for _, line := range it.lines {
			segment.ToolCalls = append(segment.ToolCalls, line.ToolCallLine)
		}
	}
	style := lineStyle(recapLines)
	if info.Recap == "" {
		style = everyLine
	}
	fixed := segmentFacts(info, facts)
	if info.BudgetTokens > 0 && len(fixed) > 0 {
		info.BudgetTokens -= (partsBytes(fixed) + text.BytesPerToken - 1) / text.BytesPerToken
	}
	showNewest(items, orDefault(c.ToolLines, defaultToolLines), linesRoom(info), loc, style)

	pieces := piecesOf(items, number, loc, style)
	words, newest := withinSegment(pieces, info)
	var out messageList
	out.add(models.RoleUser, taggedPart(core.TagSegment, headerAttrs(number, segment, loc), headerText(info, len(newest) < len(pieces))))
	out.add(models.RoleUser, fixed...)
	out.add(models.RoleUser, words...)
	for _, p := range newest {
		out.add(p.role, p.parts...)
	}
	segment.Messages = out.messages
	return segment, nil
}

// callsText writes a group of tool calls: the ref of the group with the count
// of the calls not shown, if any, then the lines shown, as style writes them.
func callsText(name ref.Ref, it item, loc *time.Location, style lineStyle) string {
	hidden := 0
	var shown []string
	for _, line := range it.lines {
		if !line.shown {
			hidden += max(line.Count, 1)
			continue
		}
		text, _ := style(line, loc)
		shown = append(shown, text)
	}
	var out []string
	if hidden > 0 {
		noun := "calls"
		if hidden == 1 {
			noun = "call"
		}
		out = append(out, fmt.Sprintf("%d %s [%s]", hidden, noun, name))
	}
	return strings.Join(append(out, shown...), "\n")
}

// callGroups returns the groups of tool calls of a Segment's closed Messages, in
// order: the calls made between two of the Messages it keeps. The group a
// `calls:` ref numbers is read back this way from the Messages in the Record.
func callGroups(closed []models.Message) [][]callLine {
	var out [][]callLine
	for _, it := range collect(closed, SegmentSettings{}, SegmentInfo{}, noPosition) {
		if it.isCalls {
			out = append(out, it.lines)
		}
	}
	return out
}

// noPosition is the position of a Message when nothing knows it.
func noPosition(models.MessageID) (core.MessagePosition, bool) { return core.MessagePosition{}, false }

// stamps reads from the positions of the closed Messages when the stretch
// began and ended, and the range of Entries it covers: what the frame stamps
// on a Segment, so every Segment is readable back by its number.
func stamps(closed []models.Message, position func(models.MessageID) (core.MessagePosition, bool)) (from, to time.Time, source core.SegmentSource) {
	var first, last core.MessagePosition
	for _, message := range closed {
		p, ok := position(message.ID)
		if !ok {
			continue
		}
		from, to = widenTimes(from, to, p.Time)
		first, last = widenEntries(first, last, p)
	}
	return from, to, core.SegmentSource{FromNumber: first.Number, ToNumber: last.Number}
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
func widenEntries(first, last, p core.MessagePosition) (core.MessagePosition, core.MessagePosition) {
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
	if len(parts) == 0 {
		return
	}
	if n := len(l.messages); n > 0 && l.messages[n-1].Role == role {
		l.messages[n-1].Parts = append(l.messages[n-1].Parts, parts...)
		return
	}
	l.messages = append(l.messages, models.Message{Role: role, Parts: slices.Clone(parts)})
}

func headerAttrs(number int, segment core.Segment, loc *time.Location) [][2]string {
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
// whether a Recap ends it and whether older messages are left out.
func headerText(info SegmentInfo, leavesOut bool) string {
	number := info.Number
	upTo := "The messages are word for word"
	switch {
	case leavesOut:
		upTo = "The newest messages are word for word; of those before them\nsome of the user's are kept, and a \"left out\" line holds the refs of your replies"
	case info.Recap != "":
		upTo = fmt.Sprintf("The messages up to recap %d are word for word", number)
	}
	if info.throughCall {
		return fmt.Sprintf("Segment %d. %s; reasoning,\nintermediate steps, tool calls and their results were left out. read_result returns what a ref\nstands for: %s\nlists tool calls, each with the ref of its result.\n%s returns the segment in full;\n%s searches all segments.",
			number, upTo, throughCall(ref.ReadResult, readResultInput{Ref: ref.Calls(number, 1).String()}),
			throughCall(ref.ReadSegment, readSegmentInput{Segment: number}), throughCall(ref.ReadSegment, readSegmentInput{Find: "text"}))
	}
	return fmt.Sprintf("Segment %[1]d. %[2]s; reasoning,\nintermediate steps, tool calls and their results were left out. read_result(ref) returns\nwhat a ref stands for: calls:%[1]d.1 lists tool calls, each with the ref of its result.\nread_segment(%[1]d) returns the segment in full; read_segment(find=\"text\") searches all segments.", number, upTo)
}

// collect walks the closed Messages in order and returns what a Segment keeps
// of them.
func collect(closed []models.Message, settings SegmentSettings, info SegmentInfo, position func(models.MessageID) (core.MessagePosition, bool)) []item {
	c := collector{
		showRefs:    info.Recap == "",
		results:     resultsByCall(closed),
		argChars:    orDefault(settings.ArgChars, defaultArgChars),
		limit:       orDefault(settings.MessageTokens, defaultMessageTokens),
		number:      info.Number,
		position:    position,
		throughCall: info.throughCall,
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
	// showRefs writes the ref of each kept Message after it.
	showRefs bool
	position func(models.MessageID) (core.MessagePosition, bool)
	items    []item
	pending  []callLine
	// throughCall words the line of a folded Message for read tools behind call.
	throughCall bool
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

// flush writes the pending tool call lines as one item, the next group.
func (c *collector) flush() {
	if len(c.pending) > 0 {
		c.items = append(c.items, item{isCalls: true, lines: c.pending})
		c.pending = nil
	}
}

// keep writes the kept Parts of a Message as an item of role, with the ref of
// the Message, when any are left.
func (c *collector) keep(role models.Role, message models.Message) {
	parts := c.keptParts(message)
	if len(parts) == 0 {
		return
	}
	if role == models.RoleAssistant && ref.Safe(string(message.ID)) {
		// A merge leaves the reply out and names it by this ref.
		parts[0] = withRef(parts[0], ref.Message(string(message.ID)))
	}
	if c.showRefs {
		parts = append(parts, refPartOf(c.number, message.ID)...)
	}
	c.items = append(c.items, item{role: role, parts: parts})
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
	if parts := c.keptParts(message); len(parts) > 0 {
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

// callLine is the line of one tool call, with its tool call recap and the
// status of its result.
func (c *collector) callLine(call models.ToolCall, at time.Time) core.ToolCallLine {
	recap, args := splitToolCallRecap(call.Arguments)
	line := core.ToolCallLine{At: at, ToolID: call.ToolID, ToolCallRecap: cutLine(recap, c.argChars), Args: cutArgs(args, c.argChars), Status: statusUnanswered}
	if r := c.results[call.ID]; r != nil {
		line.Status = r.Status
		if r.Status != models.ToolResultStatusOK {
			line.Code = string(r.Status)
		}
	}
	return line
}

func sameCall(a, b core.ToolCallLine) bool {
	return a.ToolID == b.ToolID && a.ToolCallRecap == b.ToolCallRecap && a.Args == b.Args && a.Status == b.Status && a.Code == b.Code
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
	part := taggedPart(text.SystemTag(kind), nil, text.EscapeTags(body.String()))
	part.Metadata[core.MetaTag] = core.TagSystem
	return part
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

// keptParts keeps the text of a Message word for word, and folds one past limit
// tokens: its start and its end stay, with a line between them that says how
// to read it whole. An image or a file becomes a placeholder, and reasoning is
// left out.
func (c *collector) keptParts(message models.Message) []models.ContentPart {
	size := textBytes(message.Parts)
	if size <= c.limit*text.BytesPerToken {
		out, _ := cutParts(message.Parts, size)
		return out
	}
	end := max(c.limit/foldEndDivisor, 1) * text.BytesPerToken
	out, _ := cutParts(message.Parts, end)
	fold := taggedPart(core.TagSegment, numberAttr(c.number), fmt.Sprintf("%d of the %d tokens of this message are folded here. %s returns it whole.", text.TokensOf(size-2*end), text.TokensOf(size), c.readWhole(message.ID)))
	return append(out, withRef(fold, ref.Message(string(message.ID))), models.ContentPart{Kind: models.ContentKindText, Text: lastBytes(models.TextOf(message), end)})
}

// readWhole writes the call that returns the Message id whole: by its ref, or
// with its Segment when the ID cannot stand in one.
func (c *collector) readWhole(id models.MessageID) string {
	name, safe := ref.Message(string(id)).String(), ref.Safe(string(id))
	switch {
	case safe && c.throughCall:
		return throughCall(ref.ReadResult, readResultInput{Ref: name})
	case safe:
		return fmt.Sprintf("read_result(%q)", name)
	case c.throughCall:
		return throughCall(ref.ReadSegment, readSegmentInput{Segment: c.number})
	}
	return fmt.Sprintf("read_segment(%d)", c.number)
}

// lastBytes returns the last n bytes of s, less a rune cut in half.
func lastBytes(s string, n int) string {
	from := max(len(s)-n, 0)
	for from < len(s) && !utf8.RuneStart(s[from]) {
		from++
	}
	return s[from:]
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

// cutParts keeps the first budget bytes of the text of parts, with a
// placeholder for an image or a file among them; cut says there was more.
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
