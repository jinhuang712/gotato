package window

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
)

var (
	breakdownNames = [partCount]string{"Instructions", "Tool definitions", "Segments", "Conversation", "Tool results", "Notices"}
	breakdownMarks = [partCount]*ui.SVG{
		iconToolRead,
		icon(`<path d="M13.2 6.7a3.9 3.9 0 0 1-4.8 2.2l-4.2 4.2a1.33 1.33 0 1 1-1.9-1.9L6.6 7A3.85 3.85 0 0 1 11 2l-2.4 2.4.4 2 2 .4 2.4-2.4a4 4 0 0 1-.2 2.3Z"/>`),
		menuLayers, iconChat, iconToolBash,
		icon(`<path d="M6.5 13.4a1.8 1.8 0 0 0 3 0M8 1v1m4.3 4.3a4.3 4.3 0 0 0-8.6 0c0 3.1-1.5 3.1-1.5 5h11.6c0-1.9-1.5-1.9-1.5-5Z"/>`),
	}
)

func contextNumber(n int) string {
	if n < thousand || n >= million {
		return thousands(n)
	}
	return strings.TrimSuffix(strconv.FormatFloat(float64(n)/thousand, 'f', 1, 64), ".0") + "k"
}

func (a *App) contextMeter(ctx timeline.Context, window int, height float32, rows *inspectionRows) ui.Element {
	return ui.Row().Style(s.Height(height), s.NoShrink(true), s.Gap(partsGap)).Children(func() {
		values := partTokens(ctx)
		for _, i := range heldParts(ctx) {
			var piece ui.Element
			name := fmt.Sprintf("%s · %d tokens", breakdownNames[i], values[i])
			switch {
			case rows == nil:
				piece = ui.Box()
			case i == partNotices:
				piece = ui.Box().Tooltip(name)
			default:
				open := rows.row(breakdownNames[i])
				piece = ui.ButtonBase().Label(name).Tooltip(name).Expanded(open).OnClick(func() { open.Set(!open.Peek()) }).Style(s.Cursor(s.CursorPointer))
			}
			piece.Style(s.Height(s.Fill), s.Basis(0), s.Grow(float32(values[i])), s.Radius(partsRound), s.Background(a.look.parts[i]))
		}
		if spare := window - ctx.TotalTokens; spare > 0 || ctx.TotalTokens == 0 {
			ui.Box().Style(s.Height(s.Fill), s.Grow(float32(max(1, spare))), s.Radius(partsRound), s.Background(a.look.fill2))
		}
	})
}

type requestPart struct {
	name   string
	tokens int
}

// partDetails are the parts of a request in the group at index, the largest
// first. A notice has none: ContextBuilt holds one estimate for all of them.
func partDetails(parts []core.ContextPart, index int) []requestPart {
	var out []requestPart
	for _, p := range parts {
		if p.Kind == core.ContextPartKindNotice || p.Tokens <= 0 {
			continue
		}
		if group, name := placeOf(p); group == index {
			out = append(out, requestPart{cmp.Or(name, breakdownNames[index]), p.Tokens})
		}
	}
	slices.SortStableFunc(out, func(a, b requestPart) int { return cmp.Compare(b.tokens, a.tokens) })
	return out
}

// conversationParts are the names of the parts of the conversation that have
// none of their own.
var conversationParts = map[core.ContextPartKind]string{
	core.ContextPartKindReply:     "Assistant replies",
	core.ContextPartKindUser:      "Your messages",
	core.ContextPartKindReasoning: "Reasoning",
}

// placeOf is the group a part of a request is shown in, and its name there.
func placeOf(p core.ContextPart) (group int, name string) {
	switch p.Kind {
	case core.ContextPartKindInstruction:
		return partInstructions, cmp.Or(p.Name, "System instructions")
	case core.ContextPartKindTools:
		return partTools, p.Name
	case core.ContextPartKindSegment:
		return partSegments, "Segment #" + strings.TrimPrefix(p.Name, "#")
	case core.ContextPartKindToolResult:
		return partResults, p.Name
	case core.ContextPartKindToolCall:
		return partConversation, "Tool call · " + p.Name
	}
	return partConversation, cmp.Or(conversationParts[p.Kind], p.Name)
}

func (p *contextPage) breakdown() {
	a, cv := p.a, p.cv
	ui.Column().Children(func() {
		contextHead("Breakdown", func() {
			ui.Show(func() bool { return cv.state().Context().TotalTokens > 0 }, func() { a.label("Last request") })
		})
		ui.DynamicOn(cv.historyRevision, func(_ uint64) {
			c := p.ctx.Get()
			if c.TotalTokens == 0 {
				a.label("No request recorded")
				return
			}
			for _, i := range heldParts(c) {
				p.breakdownRow(cv.history.parts, c, i)
			}
		})
	})
}

func (p *contextPage) breakdownRow(parts []core.ContextPart, c timeline.Context, i int) {
	a := p.a
	label, tokens := breakdownNames[i], partTokens(c)[i]
	line := func() {
		a.mark(breakdownMarks[i], a.look.parts[i], contextMarkSize)
		inspectionName(label)
		a.cell(contextNumber(tokens), contextNumberWidth, a.look.text)
		a.cell(shareText(float64(tokens)/float64(c.TotalTokens)), contextShareWidth, a.look.text2)
	}
	// ContextBuilt records one estimate for all notices, with no subcategories.
	if i == partNotices {
		ui.Row().Style(s.Height(contextRowHeight), s.Gap(contextRowGap), s.Padding(0, iconSize+contextRowGap, 0, 0)).
			Tooltip(fmt.Sprintf("%s · %d tokens", label, tokens)).Children(line)
		return
	}
	a.inspectionRow("breakdown-"+strconv.Itoa(i), label, p.rows.row(label), line, func() {
		for _, part := range partDetails(parts, i) {
			ui.Row().Style(s.Height(cardRow), s.Gap(gapLoose)).Children(func() {
				inspectionName(part.name).Tooltip(part.name)
				ui.Box().Style(s.Width(contextDetailBar), s.Height(2*partsRound), s.Radius(partsRound), s.Background(a.look.fill2)).Children(func() {
					ui.Box().Style(s.Width(s.Percent(100*float32(part.tokens)/float32(tokens))), s.Height(s.Fill), s.Radius(partsRound), s.Background(a.look.parts[i]))
				})
				a.cell(contextNumber(part.tokens), contextNumberWidth, a.look.text2)
			})
		}
	})
}
