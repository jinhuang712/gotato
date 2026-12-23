package window

import (
	"cmp"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The measures of the card of the Context and of its details, in points.
const (
	// cardBar is the height of the bar of the parts, cardBarOver the room
	// over it and cardBarUnder the room between it and the parts' names.
	cardBar      = 8
	cardBarOver  = 14
	cardBarUnder = 12
	// cardPart is the height of a line of two parts, cardPartGap the room
	// between the two, and cardMark the room between a mark and its name.
	cardPart    = 20
	cardPartGap = 16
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
// held, and the tokens the model takes, 0 when they are not known.
type contextNow struct {
	ctx    timeline.Context
	window int
}

// share is how full the model's context window is, from 0 to 1.
func (n contextNow) share() float32 {
	if n.window == 0 {
		return 0
	}
	return min(1, float32(n.ctx.TotalTokens)/float32(n.window))
}

// The shares of the context window at which the card warns.
const (
	contextWarn = 0.75
	contextFull = 0.9
)

// fullInk is the color of how full the context is: calm, amber when it is
// nearly full and red when it is almost full.
func (v *cardsView) fullInk(used float32, calm s.Color) s.Color {
	switch {
	case used >= contextFull:
		return v.a.look.bad
	case used >= contextWarn:
		return v.a.look.warn
	default:
		return calm
	}
}

// figure is how full the window is and what of, "12%" and "/ 400k", or the
// tokens alone when the window is not known.
func (n contextNow) figure() (figure, of string) {
	if n.window == 0 {
		return thousands(n.ctx.TotalTokens), "tokens"
	}
	return shareText(float64(n.share())), "/ " + thousands(n.window)
}

// contextBody is the height of what a medium or large card of the Context
// shows under its title.
func (v *cardsView) contextBody(c CardPref) float32 {
	body := float32(cardBarOver + cardBar)
	if held := len(heldParts(v.a.convs.current().state().Context())); c.Size == cardLarge && held > 0 {
		body += cardBarUnder + float32((held+1)/2)*cardPart
	}
	return body
}

// contextWidth is the width of what the small card over the composer says.
func (v *cardsView) contextWidth() float32 {
	figure, of := contextNow{v.a.convs.current().state().Context(), v.a.picker.windowTokens()}.figure()
	return textWidth(contextTitle, sizeCaption) + gapLoose + textWidth(figure+" "+of, sizeCaption)
}

// contextTitle names the card of the model's Context.
const contextTitle = "Context"

// contextCard is the card of the model's Context: how full it is, from
// the medium size on a bar of what the last request held, and in the large
// one each part with its tokens.
func contextCard() cardKind {
	return cardKind{
		name: cardContext, title: contextTitle, icon: menuLayers, place: placeSidebar, size: cardLarge,
		speaks: func(*App) bool { return true },
		body: func(a *App, cv *conversation, card CardPref) {
			ctx := contextOf(cv)
			ui.DynamicOn(func() contextNow { return contextNow{ctx.Get(), a.picker.windowTokens()} }, func(now contextNow) {
				a.cards.contextFace(card, now)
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
func (v *cardsView) contextFace(card CardPref, now contextNow) {
	figure, of := now.figure()
	ink := v.fullInk(now.share(), v.a.look.text)
	if card.Size == cardSmall && card.Place == placeSidebar {
		v.a.cardFigure(contextTitle, figure, of, ink)
		return
	}
	head := ui.Row().Style(s.Height(cardHead), s.NoShrink(true), s.Gap(gapTight), s.TextColor(v.a.look.text2))
	if card.Size == cardSmall {
		head.Style(s.Margin((controlHeight-2*cardBorder-cardHead)/2, 0, 0, 0))
	} else {
		head.Style(cardHeading)
	}
	head.Children(func() {
		ui.Text(contextTitle).Style(s.FontSize(sizeCaption), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		ui.Spans([]ui.Span{{Text: figure, Style: s.TextColor(ink)}, {Text: " " + of, Style: s.TextColor(v.a.look.muted)}}).
			Style(s.FontSize(sizeCaption), s.SingleLine(true), s.FontFeatures("tnum"))
	})
	if card.Size == cardSmall {
		return
	}
	bar := v.partsBar(now.ctx, cardBar).Style(s.Margin(cardBarOver, 0, 0, 0))
	if card.Size == cardLarge && now.ctx.TotalTokens > 0 {
		v.partsGrid(now.ctx)
	} else {
		clearGrip := s.Margin(cardBarOver, gapLoose, 0, 0)
		bar.Style(cardActive(clearGrip))
	}
}

// heldParts are the nonempty parts, largest first, in part order for ties.
func heldParts(ctx timeline.Context) []int {
	tokens := partTokens(ctx)
	var held []int
	for i, n := range tokens {
		if n > 0 {
			held = append(held, i)
		}
	}
	slices.SortStableFunc(held, func(i, j int) int { return cmp.Compare(tokens[j], tokens[i]) })
	return held
}

// partsGrid builds the parts the request holds in two columns, each with its
// mark, its name and its tokens.
func (v *cardsView) partsGrid(ctx timeline.Context) {
	tokens, held := partTokens(ctx), heldParts(ctx)
	if len(held) == 0 {
		return
	}
	ui.Column().Style(s.Margin(cardBarUnder, 0, 0, 0), s.MaxWidth(partsWidth)).Children(func() {
		for at := 0; at < len(held); at += 2 {
			ui.Row().Style(s.Height(cardPart), s.Gap(cardPartGap)).Children(func() {
				v.partCell(held[at], tokens[held[at]])
				if at+1 < len(held) {
					v.partCell(held[at+1], tokens[held[at+1]])
				} else {
					ui.Spacer().Style(s.Basis(0))
				}
			})
		}
	})
}

// partCell builds one part of the request in half a line of the card.
func (v *cardsView) partCell(i, tokens int) {
	ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(cardPartMark)).Children(func() {
		v.a.partMark(i)
		ui.Text(partNames[i]).Style(s.FontSize(sizeCardPart), s.LetterSpacing(-0.2), s.TextColor(v.a.look.text2), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		ui.Text(fineThousands(tokens)).Style(s.FontSize(sizeCardPart), s.SingleLine(true), s.FontFeatures("tnum"))
	})
}
