package window

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of a conversation's card, in points. The room over and under a
// card's text is the same in every state, so that its title stays where it is
// as its state changes. rowIndent is the column of the mark, which is that of
// the icon in a folder's header.
const (
	rowPadY    = 7
	titleTall  = 18
	underGap   = 3
	cardBelow  = 2
	cardLeast  = titleTall + 2*rowPadY
	headIcon   = 14
	headGap    = 7
	rowIndent  = headIcon + headGap
	placeRaise = 2
	lineTall   = 1.4
	textLines  = 2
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
// what the card shows, and the clock its age follows.
type sideCard struct {
	id    string
	facts *ui.Memo[cardFacts]
	tick  *ui.Signal[int]
}

// sideCardOf returns the card of a line of the list. Its facts follow the Session,
// its Events while it runs, the person's choices, and the clock, by which a new
// result grows old.
func (b *sidebar) sideCardOf(it sideItem, tick *ui.Signal[int]) sideCard {
	id := it.row.ID
	return sideCard{id: id, tick: tick, facts: ui.NewMemo(func() cardFacts {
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
	s, _ := a.convs.session(it.row.ID)
	s = a.convs.withEvents(s)
	c := cardSource{session: s, state: stateOf(s, a.prefs.Get(), a.cfg.Now()), place: it.sub, pinned: it.pinned, tasks: a.tasksRunning(s.ID)}
	if s.Running {
		c.live = a.convs.live(s)
	}
	return c
}

// isOpen reports whether the card is that of the open conversation.
func (b *sidebar) isOpen(c sideCard) bool { return b.a.convs.selected.Get() == c.id }

// sideGround builds the ground of a card, with what fill builds on it: the
// color of its state, which fades as the state changes, or the gray of the open
// conversation.
func (b *sidebar) sideGround(c sideCard, fill func()) {
	ctx := ui.Current()
	soft := func() style.Color { return b.stateGround(c.facts.Get().state) }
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

// stateGround is the ground of a card in a state, and one that draws nothing
// for an idle card.
func (b *sidebar) stateGround(state cardState) style.Color {
	a := b.a
	switch state {
	case cardRunning:
		return a.look.runningSoft
	case cardDone:
		return a.look.okSoft
	case cardFailed:
		return a.look.badSoft
	}
	return noGround
}

// noGround is the ground of an idle card.
var noGround = style.RGBA(0, 0, 0, 0)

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
	card.Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.MinWidth(0)).Children(func() {
			ui.Row().Style(style.Height(titleTall), style.Gap(headGap)).Children(func() {
				b.sideMark(c)
				b.sideTitle(c)
				b.sideAge(c)
			})
			b.sideUnder(c)
		})
	})
	b.rowMenu(card, c.id)
	card.OnClick(func() { b.a.open(c.id) })
}

// sideField builds a card whose title is edited: the field stands where the
// title was, and the lines under it stay.
func (b *sidebar) sideField(c sideCard) {
	ui.Column().Style(style.Padding(renameTop, 0, rowPadY, 0), style.MinHeight(cardLeast)).Children(func() {
		ui.Row().Style(style.Height(renameTall), style.NoShrink(true), style.Padding(0, rowPad), style.Gap(headGap), style.Margin(0, 0, -renameOver-underGap, 0)).Children(func() {
			b.sideMark(c)
			field := ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Padding(0, renameSide), style.Margin(0, -renameSide))
			b.a.floating(field, renameRound).Children(func() { b.a.rename.field().Style(style.Grow(1)) })
		})
		ui.Column().Style(style.Padding(0, rowPad)).Children(func() { b.sideUnder(c) })
	})
}

// sideMark builds the mark of a card's state in the column before its title,
// which is there in every state so that the title never moves.
func (b *sidebar) sideMark(c sideCard) {
	ui.Box().Style(style.Width(headIcon), style.Height(headIcon), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		ui.DynamicOn(func() cardState { return c.facts.Get().state }, b.a.stateMark)
	})
}

// sideTitle builds a card's title, which is stronger while the card has
// something to say or is the open one.
func (b *sidebar) sideTitle(c sideCard) {
	strong := func() bool { return b.isOpen(c) || c.facts.Get().state != cardIdle }
	ui.Text(func() string { return c.facts.Get().title }).
		Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0), style.When(strong, style.TextColor(b.a.look.text), style.FontWeight(style.Weight(weightMedium))))
}

// sideAge builds a card's age, which follows the clock and the list: how long
// its Run has gone, or how long ago the conversation last changed. The smallest
// card says its state in the age's color too.
func (b *sidebar) sideAge(c sideCard) {
	a := b.a
	told := func() bool { return c.facts.Get().minimal && c.facts.Get().state != cardIdle }
	ink := func() style.Color {
		if told() {
			return a.stateInk(c.facts.Get().state)
		}
		return a.look.muted
	}
	ui.Text(func() string {
		c.tick.Get()
		a.convs.sessions.Get()
		since := c.facts.Get().since
		if since.IsZero() {
			return ""
		}
		return age(a.cfg.Now().Sub(since))
	}).Style(style.FontSize(sizeCaption), style.TextColor(ink), style.SingleLine(true), style.NoShrink(true), style.FontFeatures("tnum"),
		style.When(told, style.FontWeight(style.Weight(weightMedium))))
}

// sideUnder builds the lines under a card's title, in line with it.
func (b *sidebar) sideUnder(c sideCard) {
	type shown struct {
		state cardState
		lines [cardLinesMost]cardLine
	}
	ui.DynamicOn(func() shown {
		f := c.facts.Get()
		return shown{f.state, f.lines}
	}, func(now shown) {
		for i, line := range now.lines {
			if line.kind != lineNone {
				b.sideLine(i, line, b.a.stateInk(now.state))
			}
		}
	})
}

// sideLine builds the line at a place under a card's title, with what stands at
// its end. ink is the color of the card's state.
func (b *sidebar) sideLine(at int, line cardLine, ink style.Color) {
	over, look := lineOver(line.kind), b.fit.lineLook(line.kind, ink)
	ui.Row().Key(at).Style(style.Margin(over, 0, 0, rowIndent), style.Gap(gapTight), style.NoShrink(true)).Children(func() {
		ui.Text(line.text).Style(look, style.LineHeight(lineTall), style.Grow(1), style.MinWidth(0))
		if line.end != "" {
			ui.Text(line.end).Style(style.FontSize(sizeCaption), style.TextColor(b.a.look.muted), style.SingleLine(true), style.NoShrink(true), style.FontFeatures("tnum"))
		}
		if line.pin {
			ui.Icon(iconPin).Label("Pinned").Style(style.Width(pinSize), style.Height(pinSize), style.NoShrink(true), style.TextColor(b.a.look.muted))
		}
	})
}
