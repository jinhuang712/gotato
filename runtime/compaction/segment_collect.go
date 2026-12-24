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

// This file picks what a Segment keeps of the Messages it closes: the user's
// Messages, each Run's final reply, a service's notices and the groups of tool
// calls between them. segment_build.go lays them out.

// item is one piece of a Segment, in order: what is kept of a Message, or the
// lines of a group of tool calls, of which those shown are written out. Only a
// group has lines.
type item struct {
	role  models.Role
	parts []models.ContentPart
	lines []callLine
}

// isCalls reports whether the item is a group of tool calls.
func (i item) isCalls() bool { return len(i.lines) > 0 }

// collect walks the closed Messages in order and returns what a Segment keeps
// of them.
func collect(closed []models.Message, settings SegmentSettings, info SegmentInfo, position func(models.MessageID) (core.MessagePosition, bool)) []item {
	c := collector{
		showRefs: info.Recap == "",
		results:  resultsByCall(closed),
		argChars: orDefault(settings.ArgChars, defaultArgChars),
		limit:    orDefault(settings.MessageTokens, defaultMessageTokens),
		number:   info.Number,
		position: position,
		words:    info.words(),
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
	// words says how a folded Message is read whole.
	words words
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
		c.items = append(c.items, item{lines: c.pending})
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
	kind := message.Notice.Kind
	first, last, fold := c.foldedParts(message)
	var parts []models.ContentPart
	if len(first) > 0 {
		parts = append(parts, noticePart(kind, first))
	}
	if fold != "" {
		// The line stands beside the notice's words, where nobody can write it.
		// It names no ref for a merge, which leaves notices out.
		parts = append(parts, taggedPart(core.TagSegment, numberAttr(c.number), fold), noticePart(kind, last))
	}
	if len(parts) > 0 {
		c.items = append(c.items, item{role: models.RoleUser, parts: parts})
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
	line := core.ToolCallLine{At: at, ToolID: call.ToolID, ToolCallRecap: clip(oneLine(recap), c.argChars), Args: clip(argsLine(args), c.argChars), Status: statusUnanswered}
	if r := c.results[call.ID]; r != nil {
		line.Status = r.Status
		if r.Status != models.ToolResultStatusOK {
			// The line says how the call ended, as the Status does: a Segment
			// already written holds it so.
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

// keptParts is what a Segment keeps of a Message (foldedParts), with the line
// about what is folded in a Part of its own.
func (c *collector) keptParts(message models.Message) []models.ContentPart {
	first, last, folded := c.foldedParts(message)
	if folded == "" {
		return first
	}
	fold := withRef(taggedPart(core.TagSegment, numberAttr(c.number), folded), ref.Message(string(message.ID)))
	return slices.Concat(first, []models.ContentPart{fold}, last)
}

// foldedParts keeps the text of a Message word for word, in first, and folds
// one past limit tokens: its start and its end stay, in first and last, and
// fold is the line between them that says how to read it whole. An image or a
// file becomes a placeholder, and reasoning is left out.
func (c *collector) foldedParts(message models.Message) (first, last []models.ContentPart, fold string) {
	size := textBytes(message.Parts)
	most := c.limit * text.BytesPerToken
	if size <= most {
		first, _ = splitParts(message.Parts, size, size)
		return first, nil, ""
	}
	end := max(most/foldEndDivisor, 1)
	first, last = splitParts(message.Parts, end, size-end)
	return first, last, fmt.Sprintf("%d of the %d tokens of this message are folded here. %s returns it whole.",
		text.TokensOf(size-2*end), text.TokensOf(size), c.readWhole(message.ID))
}

// readWhole writes the call that returns the Message id whole: by its ref, or
// with its Segment when the ID cannot stand in one.
func (c *collector) readWhole(id models.MessageID) string {
	if ref.Safe(string(id)) {
		return c.words.result(ref.Message(string(id)).String(), 0)
	}
	return c.words.segment(c.number, 0)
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

// splitParts returns the text of parts up to the byte start, and that from the
// byte from on, each in the Part it stood in, with a placeholder for every image
// or file where it stood. Bytes are counted over the text of all the parts.
func splitParts(parts []models.ContentPart, start, from int) (first, last []models.ContentPart) {
	at := 0
	for _, part := range parts {
		switch {
		case part.Kind == models.ContentKindReasoning:
		case !isText(part) && at <= start:
			first = append(first, placeholder(part))
		case !isText(part):
			last = append(last, placeholder(part))
		default:
			end := at + len(part.Text)
			if kept := text.Prefix(part.Text, max(start-at, 0)); kept != "" {
				first = append(first, models.ContentPart{Kind: part.Kind, Text: kept})
			}
			if kept := lastBytes(part.Text, max(end-from, 0)); kept != "" {
				last = append(last, models.ContentPart{Kind: part.Kind, Text: kept})
			}
			at = end
		}
	}
	return first, last
}

// callGroups returns the groups of tool calls of a Segment's closed Messages, in
// order: the calls made between two of the Messages it keeps. The group a
// `calls:` ref numbers is read back this way from the Messages in the Record.
func callGroups(closed []models.Message) [][]callLine {
	var out [][]callLine
	for _, it := range collect(closed, SegmentSettings{}, SegmentInfo{}, noPosition) {
		if it.isCalls() {
			out = append(out, it.lines)
		}
	}
	return out
}
