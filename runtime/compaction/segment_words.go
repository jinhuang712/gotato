package compaction

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// This file says what stays of the older Messages where not all of them fit:
// in a long Segment, and in a merge.

// piece is an item of a Segment as it is written.
type piece struct {
	role  models.Role
	parts []models.ContentPart
}

// piecesOf writes the items of Segment number.
func piecesOf(items []item, number int, loc *time.Location, style lineStyle) []piece {
	var out []piece
	group := 0
	for _, it := range items {
		if !it.isCalls() {
			out = append(out, piece{role: it.role, parts: it.parts})
			continue
		}
		group++
		name := ref.Calls(number, group)
		part := withRef(taggedPart(core.TagToolCalls, nil, callsText(name, it, loc, style)), name)
		if showsRecap(it.lines) {
			part = withMeta(part, metaToolCallRecaps, "true")
		}
		out = append(out, piece{role: models.RoleAssistant, parts: []models.ContentPart{part}})
	}
	return out
}

// olderWordsDivisor gives the user's older Messages a quarter of the room of a
// Segment that cannot keep everything, and the newest pieces the rest. A long
// Recap takes no more than three quarters of the Segment from them.
const olderWordsDivisor = 4

// linesRoomDivisor gives the tool call lines half of a Segment, so that the
// newest messages fit beside them.
const linesRoomDivisor = 2

// linesRoom is how many bytes of tool call lines a Segment has room for.
func linesRoom(info SegmentInfo) int {
	if info.BudgetTokens <= 0 {
		return math.MaxInt
	}
	return info.BudgetTokens * text.BytesPerToken / linesRoomDivisor
}

// factsRoomDivisor lets the facts of a service fill a quarter of a Segment.
const factsRoomDivisor = 4

// segmentFacts is the Part that states facts, in complete lines, as many as fit.
func segmentFacts(info SegmentInfo, facts string) []models.ContentPart {
	if facts == "" {
		return nil
	}
	attrs := numberAttr(info.Number)
	part := taggedPart(core.TagSegment, attrs, "")
	body := text.EscapeTags(facts)
	room := info.BudgetTokens*text.BytesPerToken/factsRoomDivisor - len(part.Text)
	if info.BudgetTokens > 0 && len(body) > room {
		const omitted = "[Further facts omitted]"
		if room < len(omitted) {
			return nil
		}
		end := strings.LastIndexByte(body[:room-len(omitted)], '\n')
		body = body[:end+1] + omitted
	}
	return []models.ContentPart{withMeta(taggedPart(core.TagSegment, attrs, body), metaFacts, "true")}
}

func isFact(part models.ContentPart) bool {
	return part.Metadata[core.MetaTag] == core.TagSegment && part.Metadata[metaFacts] == "true"
}

// withinSegment returns the newest of pieces that fit in the Segment's budget
// and, when some do not, what stays of those before them: the user's words.
func withinSegment(pieces []piece, info SegmentInfo) (words []models.ContentPart, newest []piece) {
	total := 0
	for _, p := range pieces {
		total += p.bytes()
	}
	most := info.BudgetTokens * text.BytesPerToken
	room := max(most-len(info.Recap)-len(headerText(info, true)), most/olderWordsDivisor)
	if info.BudgetTokens <= 0 || total <= room {
		return nil, pieces
	}
	from, left := len(pieces), room-room/olderWordsDivisor
	for from > 0 && pieces[from-1].bytes() <= left {
		from--
		left -= pieces[from].bytes()
	}
	return olderWords(pieces[:from], info.Number, room/olderWordsDivisor/text.BytesPerToken), pieces[from:]
}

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

// showsRecap reports whether a group of tool calls shows the tool call recap
// of one of its lines.
func showsRecap(lines []callLine) bool {
	return slices.ContainsFunc(lines, func(line callLine) bool { return line.shown && line.ToolCallRecap != "" })
}

// olderWords is what stays of the pieces of Segment number that do not fit
// word for word, in their order: each group of tool calls that shows a tool
// call recap, whatever its size, since the room showNewest gave the lines
// bounds them, and of the user's words and the "left out" lines between them
// the newest that fit in most tokens.
func olderWords(pieces []piece, number, most int) []models.ContentPart {
	var older messageList
	for _, p := range pieces {
		older.add(p.role, p.parts...)
	}
	parts := mergedWords([]core.Segment{{Number: number, Messages: older.messages}})
	kept := make([]bool, len(parts))
	newestOf(parts, kept, math.MaxInt, showsToolCallRecap)
	newestOf(parts, kept, most*text.BytesPerToken, isWords)
	return keptOf(parts, kept)
}

const (
	// mergedFactsDivisor lets the facts of services fill half of what a merge
	// keeps, before what the tool calls were for and the user's words.
	mergedFactsDivisor = 2
	// indexDivisor bounds the index of a merge to a quarter of what it keeps,
	// and leastIndexBytes is the room it has beside parts that fill all of it.
	indexDivisor    = 4
	leastIndexBytes = 160
)

// mergeParts selects whole parts by priority, newest first within each
// priority. The index precedes the selected parts in their original order.
func mergeParts(segments []core.Segment, most int) []models.ContentPart {
	parts := mergedWords(segments)
	kept := make([]bool, len(parts))
	room := most * text.BytesPerToken
	facts := room / mergedFactsDivisor
	left := newestOf(parts, kept, facts, isFact)
	left = newestOf(parts, kept, room-facts+left, showsToolCallRecap)
	left = newestOf(parts, kept, left, isWords)

	// Only what the selected parts leave unused adds to the least room of the
	// index, so it never evicts the user's words.
	topics := segmentIndex(segments, min(left+leastIndexBytes, room/indexDivisor))
	return append(topics, keptOf(parts, kept)...)
}

// newestOf marks as kept the newest of the parts that match, up to the first
// that does not fit in left bytes, and returns the bytes left.
func newestOf(parts []models.ContentPart, kept []bool, left int, match func(models.ContentPart) bool) int {
	for i, part := range slices.Backward(parts) {
		if !match(part) {
			continue
		}
		if len(part.Text) > left {
			break
		}
		kept[i] = true
		left -= len(part.Text)
	}
	return left
}

// keptOf returns the parts marked kept, in their order.
func keptOf(parts []models.ContentPart, kept []bool) []models.ContentPart {
	var out []models.ContentPart
	for i, part := range parts {
		if kept[i] {
			out = append(out, part)
		}
	}
	return out
}

// isWords reports whether part is user text or a "left out" line.
func isWords(part models.ContentPart) bool { return !isFact(part) && !showsToolCallRecap(part) }

// partsBytes is the size of the text of parts.
func partsBytes(parts []models.ContentPart) int {
	n := 0
	for _, part := range parts {
		n += len(part.Text)
	}
	return n
}

// bytes is the size of the piece's text.
func (p piece) bytes() int { return partsBytes(p.parts) }

// mergedWords lists what a merge keeps of the Messages that render segments: the
// service's durable facts and the user's Messages, with the line of one that
// was folded, each group of tool calls that shows a tool call recap, and one
// line with the refs of the replies and the other groups between two of them.
func mergedWords(segments []core.Segment) []models.ContentPart {
	var out []models.ContentPart
	for _, segment := range segments {
		for _, message := range segment.Messages {
			if message.Role == models.RoleAssistant {
				out = append(out, leftOut(segment.Number, message)...)
			} else {
				out = append(out, saidIn(message)...)
			}
		}
	}
	return out
}

// saidIn returns the Parts of a Segment's user Message that a merge keeps: the
// user's words and the lines that hold a ref. A notice told a fact of its
// moment, which is past.
func saidIn(message models.Message) []models.ContentPart {
	var out []models.ContentPart
	for _, part := range message.Parts {
		tag, about := part.Metadata[core.MetaTag], part.Metadata[metaRef]
		if tag == "" || tag == core.TagSegment && about != "" || isFact(part) || showsToolCallRecap(part) {
			out = append(out, part)
		}
	}
	return out
}

// leftOut is what stands for an assistant Message of the Segment numbered
// number: each group of tool calls that shows a tool call recap, and between
// two of them a line with the refs of the replies and the other groups.
func leftOut(number int, message models.Message) []models.ContentPart {
	var out []models.ContentPart
	var refs []string
	line := func() {
		if len(refs) > 0 {
			last, _ := ref.Parse(refs[len(refs)-1])
			out = append(out, withRef(taggedPart(core.TagSegment, numberAttr(number), "left out: "+strings.Join(refs, " ")), last))
			refs = nil
		}
	}
	for _, part := range message.Parts {
		about := part.Metadata[metaRef]
		switch {
		case showsToolCallRecap(part):
			line()
			out = append(out, part)
		case about != "" && part.Metadata[core.MetaTag] != core.TagSegment:
			refs = append(refs, about)
		}
	}
	line()
	return out
}
