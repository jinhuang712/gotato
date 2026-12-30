package window

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of a conversation's card, in points. The room over and under a
// card's text is the same in every state, so that its title stays where it is
// as its state changes. The status mark aligns with a sideAction's icon.
// rowIndent puts the title in line with the action's label.
const (
	rowPadY   = 7
	titleTall = 18
	underGap  = 3
	cardBelow = 2
	cardLeast = titleTall + 2*rowPadY
	headIcon  = 14
	headGap   = gapLoose
	rowIndent = iconSize + headGap
	textLines = 2
	// Keep line heights whole so marks and text round to the same pixels
	// down the list. The preview sits a point farther from the details.
	sideCaptionHeight = 17
	textOver          = underGap + 1
	// A top margin centers the mark half a point lower, at the letters' center.
	markDrop = 1
)

// The field a card's title is edited in, in points: it stands around the title
// where the title was, reaches renameOver into the room under it, and is
// renameSide wider at each end. renameRound rounds its corners, a little less
// than those of the card around it.
const (
	renameTall  = 26
	renameSide  = 6
	renameTop   = rowPadY + (titleTall-renameTall)/2
	renameOver  = renameTop + renameTall - rowPadY - titleTall - underGap
	renameRound = radiusControl - 2
)

// The grounds of a card. cardOpen is the card of the open conversation, which
// has the gray of a selected row in place of its state's color. overOpen and
// overShut are what the pointer does over the open one and over any other: a
// fill over the ground of the card.
var (
	cardOpen = style.Of(style.Background(colors.fill2))
	overOpen = style.Of(style.Pressed(style.Background(colors.fill)), style.TextColor(colors.text))
	overShut = style.Of(ground, style.TextColor(colors.text2))
)

// sideCard is the card of one conversation as it is drawn: the conversation's ID,
// and what the card shows.
type sideCard struct {
	id    string
	facts *ui.Memo[cardFacts]
}

// sideCardOf returns the card of a line of the list. Its facts follow the Session,
// its Events while it runs, the person's choices, and the clock, by which a new
// result grows old.
func (b *sidebar) sideCardOf(it sideItem, tick *ui.Signal[int]) sideCard {
	id := it.session
	b.followReadings(id, func() bool {
		return b.a.prefs.Get().sideDetails()&(showExchanges|showContext) != 0 && b.a.room.sideShown()
	})
	return sideCard{id: id, facts: ui.NewMemo(func() cardFacts {
		c := b.cardSourceOf(it, tick)
		return c.facts(c.sizeIn(b.fit.folds().of(it)))
	})}
}

// cardSourceOf is what the card of a line of the list is made from. A
// binding that calls it follows the Session, its Events while it runs, the
// results the person looked at, and the clock.
func (b *sidebar) cardSourceOf(it sideItem, tick *ui.Signal[int]) cardSource {
	a := b.a
	tick.Get()
	s, _ := a.convs.session(it.session)
	s = a.convs.withEvents(s)
	prefs, now := a.prefs.Get(), a.now()
	c := cardSource{session: s, state: stateOf(s, prefs, now), now: now, details: prefs.sideDetails(), place: it.sub, tasks: a.tasks.running(s.ID)}
	if it.sub != "" {
		c.placeIcon = a.spaces.places().groupIcon(s.Workspace)
	}
	switch {
	case s.Running:
		c.live = a.convs.live(s)
	case s.Helpers > 0:
		c.live = liveFacts{doing: agentsWork(s.Helpers), text: c.result()}
	}
	if c.details&(showExchanges|showContext) != 0 {
		var tokens int
		c.exchanges, tokens, c.known = b.readingsOf(s)
		if c.details&showContext != 0 && tokens > 0 {
			c.share = b.contextShare(s.ID, s.Model, tokens)
		}
	}
	return c
}

func (b *sidebar) contextShare(id, model string, tokens int) float64 {
	a := b.a
	if a.convs.selected.Get() == id {
		model = a.picker.model()
	}
	m, _ := a.catalog.info(model)
	if m.WindowTokens == 0 {
		return 0
	}
	return float64(tokens) / float64(m.WindowTokens)
}

// isOpen reports whether the card is that of the open conversation.
func (b *sidebar) isOpen(c sideCard) bool { return b.a.convs.selected.Get() == c.id }

// sideGround builds the ground of a card, with what fill builds on it: the
// color of its state, which fades as the state changes, or the gray of the open
// conversation.
func (b *sidebar) sideGround(c sideCard, fill func()) {
	ctx := ui.Current()
	soft := func() style.Color {
		f := c.facts.Get()
		if f.paused {
			return cardSigns[cardIdle].ground
		}
		return cardSigns[f.state].ground
	}
	faded := ui.NewAnimatedColor(ui.Untrack(soft), fadeMotion)
	ui.Watch(soft, func(to, _ style.Color) {
		if ctx.Preferences().ReduceMotion {
			faded.Jump(to)
			return
		}
		faded.Set(to)
	})
	ui.Column().Key(c.id).Style(style.Radius(radiusControl), style.Margin(0, 0, cardBelow, 0), style.NoShrink(true), style.Dynamic(func() style.Attr {
		if b.isOpen(c) {
			return cardOpen
		}
		return style.Background(faded.Get())
	})).Children(fill)
}

// sideButton builds a card as the person reads it: a button that opens the
// conversation.
func (b *sidebar) sideButton(c sideCard) {
	card := ui.ButtonBase().Key("open").Style(style.Padding(rowPadY, rowPad), style.Radius(radiusControl), style.FontSize(sizeUI),
		style.Dynamic(func() style.Attr {
			if b.isOpen(c) {
				return overOpen
			}
			return overShut
		}))
	var title ui.Element
	card.Description(func() string { return c.facts.Get().described() }).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.MinWidth(0)).Children(func() {
			ui.Row().Style(style.Height(titleTall), style.Gap(headGap)).Children(func() {
				sideMark(c)
				title = b.sideTitle(c)
				c.besideTitle()
			})
			sideUnder(c)
		})
	})
	cut := title.Truncated()
	tellValues(card, func() tipWords {
		f := c.facts.Get()
		if cut.Get() {
			return f.unseen(f.title)
		}
		return f.unseen("")
	})
	besideSidebar(card)
	b.rowMenu(card, c.id)
	card.OnClick(func() { b.a.open(c.id) })
}

// sideField builds a card whose title is edited: the field stands where the
// title was, and the lines under it stay.
func (b *sidebar) sideField(c sideCard) {
	ui.Column().Style(style.Padding(renameTop, 0, rowPadY, 0), style.MinHeight(cardLeast)).Children(func() {
		ui.Row().Style(style.Height(renameTall), style.NoShrink(true), style.Padding(0, rowPad), style.Gap(headGap), style.Margin(0, 0, -renameOver-underGap, 0)).Children(func() {
			sideMark(c)
			field := ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Padding(0, renameSide), style.Margin(0, -renameSide))
			floating(field, renameRound).Children(func() { b.a.rename.field().Style(style.Grow(1)) })
		})
		ui.Column().Style(style.Padding(0, rowPad)).Children(func() { sideUnder(c) })
	})
}

// sideMark builds the mark of a card's state in the column before its title,
// which is there in every state so that the title never moves.
func sideMark(c sideCard) {
	markSlot(func() { ui.DynamicOn(func() sign { return c.facts.Get().status }, drawSideMark) })
}

// markSlot builds the column before the text of a row of the list, with what
// mark builds in its middle.
func markSlot(mark func()) {
	ui.Box().Style(style.Width(iconSize), style.Height(headIcon), style.Margin(markDrop, 0, 0, 0), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(mark)
}

// headMark builds the icon of a group's header in its markSlot.
func headMark(mark symbol) {
	markSlot(func() { mark.draw(headIcon) })
}

// Titles use the primary ink. Open, active and unread cards have more weight.
func (b *sidebar) sideTitle(c sideCard) ui.Element {
	strong := func() bool { return b.isOpen(c) || c.facts.Get().state != cardIdle }
	return ui.Text(func() string { return c.facts.Get().title }).
		Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0), style.TextColor(colors.text), style.When(strong, style.FontWeight(weightMedium)))
}

// sideUnder builds the rows and the lines under a card's title, in line with it.
func sideUnder(c sideCard) {
	c.belowTitle()
	type shown struct {
		state cardState
		lines [cardLinesMost]cardLine
	}
	ui.DynamicOn(func() shown {
		f := c.facts.Get()
		return shown{f.state, f.lines}
	}, func(now shown) {
		for i, line := range now.lines {
			if line.underRows() {
				sideLine(i, line, cardSigns[now.state].ink)
			}
		}
	})
}

// sideLine builds the line at a place under a card's rows, with the grid of its
// steps at its end. ink is the color of the card's state.
func sideLine(at int, line cardLine, ink style.Color) {
	row := ui.Row().Key(at).Style(style.Margin(lineOver(line.kind), 0, 0, rowIndent), style.Gap(gapTight), style.NoShrink(true), style.Align(style.Center))
	if line.kind != lineText {
		row.Style(style.Height(sideCaptionHeight))
	}
	row.Children(func() {
		ui.Text(line.text).Style(lineLook(line.kind, ink), style.Grow(1), style.MinWidth(0))
		if line.steps.all > 0 {
			sideSteps(line.steps)
		}
	})
}
