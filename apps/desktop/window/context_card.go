package window

import (
	"cmp"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The measures of the card of the Context and of its details, in points.
const (
	// partColumns is how many columns the parts stand in, cardPart the height of
	// a part, cardPartGap the least room between two of them, and cardMark the
	// room between a mark and its name.
	partColumns = 2
	cardPart    = 20
	cardPartGap = 10
	cardMark    = 3
	// cardPartMark is the room between the mark of a part and its name.
	cardPartMark = 6
	// partsWidth is the most width the parts take: what a card in the sidebar
	// has inside it, so that over the composer a part's name and its tokens
	// stay beside each other and do not stand across the card.
	partsWidth = overviewWidth - 2*overviewPad - 2*cardBorder - 2*cardPadX
	// sizeCardPart is the text of a part.
	sizeCardPart = 11.5
)

// contextNow is what the card of the Context shows: what the last request
// held, nothing before there is one, and the tokens the model takes, 0 when they
// are not known.
type contextNow struct {
	ctx    timeline.Context
	window int
}

// share is how full the model's context window is, 1 for a full one. It is more
// for a request that does not fit, such as one of a model with a larger window.
func (n contextNow) share() float64 {
	if n.window == 0 {
		return 0
	}
	return float64(n.ctx.TotalTokens) / float64(n.window)
}

// The shares of the context window at which the card warns.
const (
	contextWarn = 0.75
	contextFull = 0.9
)

// fullInk is the color of how full the context is: calm, amber when it is
// nearly full and red when it is almost full.
func fullInk(used float64, calm s.Color) s.Color {
	switch {
	case used >= contextFull:
		return colors.bad
	case used >= contextWarn:
		return colors.warn
	default:
		return calm
	}
}

// figure is how full the window is and what of, "12%" and "/ 400k", the tokens
// alone when the window is not known, or notKnown before there is a request.
func (n contextNow) figure() (figure, of string) {
	if n.ctx.TotalTokens == 0 {
		return notKnown, ""
	}
	if n.window == 0 {
		return thousands(n.ctx.TotalTokens), "tokens"
	}
	return shareText(n.share()), "/ " + thousands(n.window)
}

// contextBody is the height of what a medium or large card of the Context
// shows under its title.
func (v *cardsView) contextBody(c CardPref) float32 {
	body := curveOver + stripSquares.tall()
	if held := len(heldParts(lastContext(v.a.convs.current()))); c.Size == cardLarge && held > 0 {
		body += cardBarUnder + float32((held+partColumns-1)/partColumns)*cardPart
	}
	return body
}

// contextWidth is the width of what the small card over the composer says.
func (v *cardsView) contextWidth() float32 {
	figure, of := contextNow{lastContext(v.a.convs.current()), v.a.picker.windowTokens()}.figure()
	return textWidth(contextTitle, sizeCaption) + gapLoose + textWidth(strings.TrimSpace(figure+" "+of), sizeCaption)
}

// contextTitle names the card of the model's Context.
const contextTitle = "Context"

// contextCard is the card of the model's Context: how full it is, in squares of
// which the empty ones are the room left, from the medium size on what the last
// request held, and in the large one each part with its tokens.
func contextCard() cardKind {
	return cardKind{
		name: cardContext, title: contextTitle, icon: iconLayers, place: placeSidebar, size: cardLarge,
		body: func(a *App, cv *conversation, card CardPref) {
			ctx := contextOf(cv)
			ui.DynamicOn(func() contextNow { return contextNow{ctx.Get(), a.picker.windowTokens()} }, func(now contextNow) {
				contextFace(card, now)
			})
		},
		tall: func(a *App, card CardPref, _ float32) float32 { return a.cards.contextBody(card) },
		line: func(a *App) float32 { return a.cards.contextWidth() },
		page: cardPage{reports: true, view: func(a *App, cv *conversation, item string) chartView {
			a.sizes.look()
			return a.newContextPage(cv, item)
		}},
	}
}

// contextFace builds the card at each size.
func contextFace(card CardPref, now contextNow) {
	figure, of := now.figure()
	ink := fullInk(now.share(), colors.text)
	if card.Size == cardSmall && card.Place == placeSidebar {
		cardFigure(contextTitle, figure, of, ink)
		if now.window > 0 {
			used := squarePart{float64(now.ctx.TotalTokens), fullInk(now.share(), colors.running)}
			cardFoot(func() { shareSquares(lowStripSquares, now.withRoom(used)) })
		}
		return
	}
	full := func() {
		spans := []ui.Span{{Text: figure, Style: s.TextColor(ink)}}
		if of != "" {
			spans = append(spans, ui.Span{Text: " " + of, Style: s.TextColor(colors.muted)})
		}
		ui.Spans(spans).
			Style(s.FontSize(sizeCaption), s.SingleLine(true), s.NoShrink(true), s.FontFeatures("tnum"))
	}
	if card.Size == cardSmall {
		lineFaceWith(contextTitle, full)
		return
	}
	headLine(contextTitle, full)
	shareSquares(stripSquares, now.parts()).Style(s.Margin(curveOver, 0, 0, 0))
	if card.Size == cardLarge && now.ctx.TotalTokens > 0 {
		partsGrid(now.ctx)
	}
}

// parts are what the last request held as squares, and the room left.
func (n contextNow) parts() []squarePart {
	tokens := partTokens(n.ctx)
	var held []squarePart
	for _, part := range heldParts(n.ctx) {
		held = append(held, squarePart{float64(tokens[part]), partSigns[part].ink})
	}
	return n.withRoom(held...)
}

// withRoom adds the room left in the window to what is held, while there is some.
func (n contextNow) withRoom(held ...squarePart) []squarePart {
	if spare := n.window - n.ctx.TotalTokens; spare > 0 {
		held = append(held, squarePart{float64(spare), colors.fill2})
	}
	return held
}

// heldParts are the nonempty parts, largest first, in part order for ties.
func heldParts(ctx timeline.Context) []partKind {
	tokens := partTokens(ctx)
	var held []partKind
	for i, n := range tokens {
		if n > 0 {
			held = append(held, partKind(i))
		}
	}
	slices.SortStableFunc(held, func(i, j partKind) int { return cmp.Compare(tokens[j], tokens[i]) })
	return held
}

// partsGrid builds the parts the request holds in two columns, each with its
// mark, its name and its tokens. A column is as wide as its widest part, and what
// is left stands between the two, so that a long name finds room beside a short
// one.
func partsGrid(ctx timeline.Context) {
	tokens, held := partTokens(ctx), heldParts(ctx)
	ui.Row().Style(s.Margin(cardBarUnder, 0, 0, 0), s.MaxWidth(partsWidth), s.Gap(cardPartGap), s.Align(s.Start), s.Justify(s.SpaceBetween)).Children(func() {
		for first := range partColumns {
			ui.Column().Style(s.NoShrink(true), s.Gap(0)).Children(func() {
				for at := first; at < len(held); at += partColumns {
					partCell(held[at], tokens[held[at]])
				}
			})
		}
	})
}

// partCell builds one part of the request in its column of the card.
func partCell(part partKind, tokens int) {
	ui.Row().Style(s.Height(cardPart), s.Gap(cardPartMark)).Children(func() {
		partMark(partSigns[part].ink)
		ui.Text(partSigns[part].name).Style(s.FontSize(sizeCardPart), s.TextColor(colors.text2), s.SingleLine(true), s.Grow(1), s.NoShrink(true))
		ui.Text(thousands(tokens)).Style(s.FontSize(sizeCardPart), s.SingleLine(true), s.FontFeatures("tnum"), s.NoShrink(true))
	})
}
