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

// piece is an item of a Segment as it is written. keep is a group of tool
// calls that shows the tool call recap of one at least: what the calls were
// for stays in a Segment that runs out of room, before the user's older words.
type piece struct {
	role  models.Role
	parts []models.ContentPart
	keep  bool
}

// piecesOf writes the items of Segment number.
func piecesOf(items []item, number int, loc *time.Location, style lineStyle) []piece {
	var out []piece
	group := 0
	for _, it := range items {
		if !it.isCalls {
			out = append(out, piece{role: it.role, parts: it.parts})
			continue
		}
		group++
		name := ref.Calls(number, group)
		part := withRef(taggedPart(core.TagToolCalls, nil, callsText(name, it, loc, style)), name)
		out = append(out, piece{role: models.RoleAssistant, parts: []models.ContentPart{part}, keep: showsRecap(it.lines)})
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

// showsRecap reports whether a group of tool calls shows the tool call recap
// of one of its lines.
func showsRecap(lines []callLine) bool {
	return slices.ContainsFunc(lines, func(line callLine) bool { return line.shown && line.ToolCallRecap != "" })
}

// olderWords is what stays of the pieces of Segment number that do not fit
// word for word: each group of tool calls that shows a tool call recap,
// whole, and of the user's words and the "left out" lines between them, the
// newest that fit in most tokens. The groups stay whatever their size: the
// room showNewest gave the lines bounds them.
func olderWords(pieces []piece, number, most int) []models.ContentPart {
	units := olderUnits(pieces, number)
	left := most * text.BytesPerToken
	var out [][]models.ContentPart
	for _, unit := range slices.Backward(units) {
		if !unit.keep {
			size := partsBytes(unit.parts)
			if size > left {
				left = -1
				continue
			}
			left -= size
		}
		out = append(out, unit.parts)
	}
	slices.Reverse(out)
	return slices.Concat(out...)
}

// olderUnit is what olderWords keeps or leaves out as one: a group of tool
// calls that shows a tool call recap, or one Part of the words.
type olderUnit struct {
	parts []models.ContentPart
	keep  bool
}

// olderUnits writes the pieces as olderWords weighs them: a run of pieces
// between two groups to keep becomes the words of a merge, so its replies and
// groups share one "left out" line as before.
func olderUnits(pieces []piece, number int) []olderUnit {
	var out []olderUnit
	var run messageList
	flush := func() {
		for _, part := range mergedWords([]core.Segment{{Number: number, Messages: run.messages}}) {
			out = append(out, olderUnit{parts: []models.ContentPart{part}})
		}
		run = messageList{}
	}
	for _, p := range pieces {
		if p.keep {
			flush()
			out = append(out, olderUnit{parts: p.parts, keep: true})
			continue
		}
		run.add(p.role, p.parts...)
	}
	flush()
	return out
}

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
// user's Messages and a service's notices as they are, with the line of one that
// was folded, and one line with the refs of the replies and the groups of tool
// calls between two of them.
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
		if tag == "" || tag == core.TagSegment && about != "" {
			out = append(out, part)
		}
	}
	return out
}

// leftOut is the line that stands for an assistant Message of the Segment
// numbered number: the refs of its replies and its groups of tool calls.
func leftOut(number int, message models.Message) []models.ContentPart {
	var refs []string
	for _, part := range message.Parts {
		about := part.Metadata[metaRef]
		if about != "" && part.Metadata[core.MetaTag] != core.TagSegment {
			refs = append(refs, about)
		}
	}
	if len(refs) == 0 {
		return nil
	}
	last, _ := ref.Parse(refs[len(refs)-1])
	return []models.ContentPart{withRef(taggedPart(core.TagSegment, numberAttr(number), "left out: "+strings.Join(refs, " ")), last)}
}

// newestWords returns the last of parts that fit in most tokens.
func newestWords(parts []models.ContentPart, most int) []models.ContentPart {
	left := most * text.BytesPerToken
	from := len(parts)
	for from > 0 && len(parts[from-1].Text) <= left {
		from--
		left -= len(parts[from].Text)
	}
	return parts[from:]
}
