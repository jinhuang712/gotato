package window

import (
	"cmp"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// sizeOf says a part with its exact size, for the page rounds it.
func sizeOf(part partKind, tokens int) string {
	return partSigns[part].name + " · " + plural(tokens, "token")
}

// openPart says whether the row of a part is open. The part of the bar opens it
// as the row does.
func (r *inspectionRows) openPart(part partKind) *ui.Signal[bool] {
	return r.row("part-" + strconv.Itoa(int(part)))
}

func (a *App) contextMeter(ctx timeline.Context, window int, height float32, rows *inspectionRows) ui.Element {
	return ui.Row().Style(s.Height(height), s.NoShrink(true), s.Gap(partsGap)).Children(func() {
		values := partTokens(ctx)
		for _, i := range heldParts(ctx) {
			var piece ui.Element
			name := sizeOf(i, values[i])
			switch {
			case rows == nil:
				piece = ui.Box()
			case i == partNotices:
				piece = ui.Box().Tooltip(name)
			default:
				open := rows.openPart(i)
				piece = ui.ButtonBase().Label(name).Tooltip(name).Expanded(open).OnClick(func() { open.Set(!open.Peek()) }).Style(s.Cursor(s.CursorPointer))
			}
			piece.Style(s.Height(s.Fill), s.Basis(0), s.Grow(float32(values[i])), s.Radius(partsRound), s.Background(partSigns[i].ink))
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

// partDetails are what one part of a request holds, the largest first. A notice
// has none: ContextBuilt holds one estimate for all of them.
func partDetails(held []core.ContextPart, in partKind) []requestPart {
	var out []requestPart
	for _, p := range held {
		if p.Kind == core.ContextPartKindNotice || p.Tokens <= 0 {
			continue
		}
		if part, name := placeOf(p); part == in {
			out = append(out, requestPart{cmp.Or(name, partSigns[in].name), p.Tokens})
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

// placeOf is the part that a piece of a request is shown in, and its name there.
func placeOf(p core.ContextPart) (part partKind, name string) {
	switch p.Kind {
	case core.ContextPartKindInstruction:
		return partInstructions, cmp.Or(p.Name, "System instructions")
	case core.ContextPartKindTools:
		return partTools, p.Name
	case core.ContextPartKindSegment:
		return partSegments, "Segment #" + p.Name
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
		headingRow("Breakdown", func() {
			ui.Show(func() bool { return cv.state().Context().TotalTokens > 0 }, func() { a.label("Last request") })
		})
		ui.DynamicOn(p.contents.Get, func(held *timeline.Contents) {
			c := p.ctx.Get()
			if c.TotalTokens == 0 {
				a.label("No request recorded")
				return
			}
			for _, i := range heldParts(c) {
				p.breakdownRow(held.Parts, c, i)
			}
		})
	})
}

func (p *contextPage) breakdownRow(parts []core.ContextPart, c timeline.Context, i partKind) {
	a := p.a
	sign, tokens := partSigns[i], partTokens(c)[i]
	line := func() {
		a.mark(sign.mark, sign.ink, contextMarkSize)
		inspectionName(sign.name)
		a.cell(fineThousands(tokens), contextNumberWidth, a.look.text)
		a.cell(shareText(float64(tokens)/float64(c.TotalTokens)), contextShareWidth, a.look.text2)
	}
	// ContextBuilt records one estimate for all notices, with no subcategories.
	if i == partNotices {
		ui.Row().Style(s.Height(contextRowHeight), s.Gap(contextRowGap), s.Padding(0, iconSize+contextRowGap, 0, 0)).
			Tooltip(sizeOf(i, tokens)).Children(line)
		return
	}
	a.inspectionRow("breakdown-"+strconv.Itoa(int(i)), sign.name, p.rows.openPart(i), line, func() {
		for _, part := range partDetails(parts, i) {
			ui.Row().Style(s.Height(cardRow), s.Gap(gapLoose)).Children(func() {
				inspectionName(part.name).Tooltip(part.name)
				ui.Box().Style(s.Width(contextDetailBar), s.Height(2*partsRound), s.Radius(partsRound), s.Background(a.look.fill2)).Children(func() {
					ui.Box().Style(s.Width(s.Percent(100*float32(part.tokens)/float32(tokens))), s.Height(s.Fill), s.Radius(partsRound), s.Background(sign.ink))
				})
				a.cell(fineThousands(part.tokens), contextNumberWidth, a.look.text2)
			})
		}
	})
}
