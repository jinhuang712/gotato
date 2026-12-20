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
	cardPartGap = 10
	cardMark    = 5
	// partsWidth is the most width the parts take: what a card in the sidebar
	// has inside it, so that over the composer a part's name and its tokens
	// stay beside each other and do not stand across the card.
	partsWidth = overviewWidth - 2*overviewPad - 2 - 2*cardPadX
	// sizeCardPart is the text of a part.
	sizeCardPart = 11.5
	// The arrow on a single line clears the resize grip.
	contextIconSlot   = iconSize + gapTight
	contextArrowInset = cornerSize - smallPad
	// detailsWidth is the width of a card's details.
	detailsWidth = 280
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
	line := textWidth("Context", sizeCaption) + gapLoose + textWidth(figure+" "+of, sizeCaption)
	return line + 2*contextIconSlot + contextArrowInset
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
	}
}

var (
	contextDots = icon(`<path stroke-width="2.7" d="M5.5 3v.01M10.5 3v.01M5.5 8v.01M10.5 8v.01M5.5 13v.01M10.5 13v.01"/>`)
	contextGrip = icon(`<path stroke-width="4" d="M3 13 13 3"/>`)
	contextHint = s.Of(s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1)))
)

// contextFace builds the card at each size. The dots and arrows mark the
// card's existing drag and click actions.
func (a *App) contextFace(card CardPref, now contextNow) {
	figure, of := now.figure()
	ink := a.fullInk(now.share(), a.look.text)
	numberBelow := card.Size == cardSmall && card.Place == placeSidebar
	head := ui.Row().Style(s.Height(cardHead), s.NoShrink(true), s.Gap(gapTight), s.TextColor(a.look.text2))
	inset := float32(0)
	if card.Size == cardSmall && card.Place == placeComposer {
		inset = contextArrowInset
		head.Style(s.Margin((controlHeight-2-cardHead)/2, 0, 0, 0))
	}
	head.Children(func() {
		mark := s.Of(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true))
		ui.Box().Style(mark, s.Cursor(s.CursorGrab)).Children(func() {
			ui.Icon(menuLayers).Style(mark, s.GroupHover(s.Opacity(0)), s.GroupFocusWithin(s.Opacity(0)))
			ui.Icon(contextDots).Style(mark, s.Position(s.Absolute), contextHint)
		})
		ui.Text("Context").Style(s.FontSize(sizeCaption), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		if !numberBelow {
			shift := s.X(-contextIconSlot - inset)
			ui.Spans([]ui.Span{{Text: figure, Style: s.TextColor(ink)}, {Text: " " + of, Style: s.TextColor(a.look.muted)}}).
				Style(s.FontSize(sizeCaption), s.SingleLine(true), s.FontFeatures("tnum"), s.GroupHover(shift), s.GroupFocusWithin(shift))
		}
		ui.Icon(iconExpand).Style(mark, s.Position(s.Absolute), s.Right(inset), contextHint)
	})
	if card.Size == cardSmall {
		if numberBelow {
			a.cardNumber(figure, of, ink)
		}
		return
	}
	bar := a.partsBar(now.ctx, cardBar).Style(s.Margin(cardBarOver, 0, 0, 0))
	if card.Size == cardLarge && now.ctx.TotalTokens > 0 {
		a.partsGrid(now.ctx)
	} else {
		clearGrip := s.Margin(cardBarOver, gapLoose, 0, 0)
		bar.Style(s.GroupHover(clearGrip), s.GroupFocusWithin(clearGrip))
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

// contextLink ends a usage card's details with a link to the usage ledger.
func (a *App) contextLink(open *ui.Signal[bool]) {
	ui.Box().Style(s.Height(1), s.Margin(0, 0, panelPad, 0), s.Background(a.look.line))
	a.menuRow("details-open", "Open usage", nil).OnClick(func() {
		open.Set(false)
		a.openContextAt(usageTarget)
	})
}
