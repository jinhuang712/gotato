package window

import (
	"fmt"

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
	cardPartGap = 10
	cardMark    = 5
	// partsWidth is the most width the parts take: what a card in the sidebar
	// has inside it, so that over the composer a part's name and its tokens
	// stay beside each other and do not stand across the card.
	partsWidth = overviewWidth - 2*overviewPad - 2 - 2*cardPadX
	// sizeCardPart is the text of a part.
	sizeCardPart = 11.5
	// detailsWidth is the width of a card's details, and detailsBar the height
	// of the bar of the parts in those of the Context.
	detailsWidth = 280
	detailsBar   = 6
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
// nearly full and red when it is about to be compacted.
func (a *App) fullInk(used float32, calm s.Color) s.Color {
	switch {
	case used >= contextFull:
		return a.look.bad
	case used >= contextWarn:
		return a.look.warn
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
func (a *App) contextBody(c CardPref) float32 {
	body := float32(cardBarOver + cardBar)
	if held := len(heldParts(a.conv().state().Context())); c.Size == cardLarge && held > 0 {
		body += cardBarUnder + float32((held+1)/2)*cardPart
	}
	return body
}

// contextWidth is the width of what the small card over the composer says.
func (a *App) contextWidth() float32 {
	figure, of := contextNow{a.conv().state().Context(), a.windowTokens()}.figure()
	return textWidth("Context", sizeCaption) + gapLoose + textWidth(figure+" "+of, sizeCaption)
}

// contextCard is the card of the model's Context: how full it is, from
// the medium size on a bar of what the last request held, and in the large
// one each part with its tokens.
func (a *App) contextCard(cv *conversation, card CardPref) cardFace {
	return cardFace{
		label: "Context card",
		body: func() {
			ctx := contextOf(cv)
			ui.DynamicOn(func() contextNow { return contextNow{ctx.Get(), a.windowTokens()} }, func(now contextNow) {
				a.contextFace(card, now)
			})
		},
		details: func(open *ui.Signal[bool]) { a.contextDetails(cv, open) },
	}
}

// contextFace builds what the card of the Context shows at its size.
func (a *App) contextFace(card CardPref, now contextNow) {
	figure, of := now.figure()
	line := func() string { return figure + " " + of }
	switch {
	case card.Size != cardSmall:
		a.cardTitle("Context", line, a.fullInk(now.share(), a.look.muted))
		a.partsBar(now.ctx, cardBar).Style(s.Margin(cardBarOver, 0, 0, 0))
		if card.Size == cardLarge {
			a.partsGrid(now.ctx)
		}
	case card.Place == placeComposer:
		ui.Row().Style(s.Height(s.Fill), s.Gap(gapLoose)).Children(func() {
			a.cardTitle("Context", line, a.fullInk(now.share(), a.look.text))
		})
	default:
		a.cardFigure("Context", figure, of, a.fullInk(now.share(), a.look.text))
	}
}

// heldParts are the parts a request holds something of.
func heldParts(ctx timeline.Context) []int {
	var held []int
	for i, n := range partTokens(ctx) {
		if n > 0 {
			held = append(held, i)
		}
	}
	return held
}

// partsGrid builds the parts the request holds in two columns, each with its
// mark, its name and its tokens.
func (a *App) partsGrid(ctx timeline.Context) {
	tokens, held := partTokens(ctx), heldParts(ctx)
	if len(held) == 0 {
		return
	}
	ui.Column().Style(s.Margin(cardBarUnder, 0, 0, 0), s.MaxWidth(partsWidth)).Children(func() {
		for at := 0; at < len(held); at += 2 {
			ui.Row().Style(s.Height(cardPart), s.Gap(cardPartGap)).Children(func() {
				a.partCell(held[at], tokens[held[at]])
				if at+1 < len(held) {
					a.partCell(held[at+1], tokens[held[at+1]])
				} else {
					ui.Spacer().Style(s.Basis(0))
				}
			})
		}
	})
}

// partCell builds one part of the request in half a line of the card.
func (a *App) partCell(i, tokens int) {
	ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(cardMark)).Children(func() {
		a.partMark(i)
		ui.Text(partNames[i]).Style(s.FontSize(sizeCardPart), s.TextColor(a.look.text2), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		ui.Text(thousands(tokens)).Style(s.FontSize(sizeCardPart), s.SingleLine(true), s.FontFeatures("tnum"))
	})
}

// contextDetails builds what a click on the card of the Context opens: the
// tokens of the window, each part of the request with its share, and what can
// be done about them. The cache and the cost have cards of their own. Clearing
// open closes it.
func (a *App) contextDetails(cv *conversation, open *ui.Signal[bool]) {
	ctx := contextOf(cv)
	ui.Column().Style(s.Padding(menuPad/2, menuPad, menuPad, menuPad)).Children(func() {
		ui.Text(func() string { return a.contextLine(ctx.Get()) }).Style(s.FontSize(sizeUI), s.FontFeatures("tnum"), s.SingleLine(true))
		ui.DynamicOn(ctx.Get, func(c timeline.Context) { a.partsList(c, detailsBar) })
	})
	a.contextLink(open)
	ui.Show(func() bool { return !cv.state().Run().Running }, func() {
		a.menuRow("details-compact", "Compact now", nil).OnClick(func() {
			open.Set(false)
			a.compact(cv)
		})
	})
}

// contextLink builds what ends the details of a card that speaks of the model's
// Context: a hairline, and the way to the Context view.
func (a *App) contextLink(open *ui.Signal[bool]) {
	ui.Box().Style(s.Height(1), s.Margin(0, 0, panelPad, 0), s.Background(a.look.line))
	a.menuRow("details-open", "Open Context", nil).OnClick(func() {
		open.Set(false)
		a.ToggleContext()
	})
}

// contextLine says how many tokens the last request held, of how many the
// model takes, and how often the Context was compacted once it was.
func (a *App) contextLine(ctx timeline.Context) string {
	line := thousands(ctx.TotalTokens) + " tokens"
	if window := a.windowTokens(); window > 0 {
		line = thousands(ctx.TotalTokens) + " of " + thousands(window) + " tokens"
	}
	switch ctx.Compactions {
	case 0:
		return line
	case 1:
		return line + ", compacted once"
	default:
		return fmt.Sprintf("%s, compacted %d times", line, ctx.Compactions)
	}
}
