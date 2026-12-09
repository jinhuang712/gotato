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

// The ring around the open conversation's card, in points and as a share of
// the text color.
const (
	openRing  = 1.5
	openAlpha = 0.5
)

// The sizes of the marks of the states, in points. The tick is drawn in a
// circle, and the ring of a Run with a line of ringLine.
const (
	ringSize  = 8
	ringLine  = 1.5
	tickRound = 13
	tickSize  = 12
	failSize  = 7
)

// The field a card's title is edited in, in points: it stands around the title
// where the title was, reaches renameOver into the room under it, and is
// renameSide wider at each end.
const (
	renameTall = 26
	renameSide = 6
	renameTop  = rowPadY + (titleTall-renameTall)/2
	renameOver = renameTop + renameTall - rowPadY - titleTall - underGap
)

// iconTick is the tick in the mark of a result that is new.
var iconTick = icon(`<path d="m4.6 8.3 2.3 2.3 4.5-4.9"/>`)

// The grounds of a card. cardOpen is the card of the open conversation, and
// overOpen and overShut what the pointer does over the open one and over any
// other: a fill over the ground of the card's state.
var (
	cardOpen = style.Of(style.Background(colors.fill),
		style.Shadow(style.BoxShadow{Spread: openRing, Color: colors.text.Alpha(openAlpha), Inset: true}))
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
func (a *App) sideCardOf(it sideItem, tick *ui.Signal[int]) sideCard {
	id := it.row.ID
	return sideCard{id: id, tick: tick, facts: ui.NewMemo(func() cardFacts {
		tick.Get()
		s, _ := a.session(id)
		p := a.prefs.Get()
		c := cardSource{session: s, state: stateOf(s, p, a.cfg.Now()), place: it.sub}
		if s.Running {
			c.live = a.live(s)
		}
		return c.facts(viewSize.value(p))
	})}
}

// isOpen reports whether the card is that of the open conversation.
func (a *App) isOpen(c sideCard) bool { return a.selected.Get() == c.id }

// sideGround builds the ground of a card, with what fill builds on it: the
// color of its state, which fades as the state changes, or the ring around the
// open conversation.
func (a *App) sideGround(c sideCard, fill func()) {
	ctx := ui.Current()
	soft := func() style.Color { return a.stateGround(c.facts.Get().state) }
	faded := ui.NewAnimatedColor(ui.Untrack(soft), fadeMotion)
	ui.Watch(soft, func(to, _ style.Color) {
		if ctx.Preferences().ReduceMotion {
			faded.Jump(to)
			return
		}
		faded.Set(to)
	})
	ui.Column().Key(c.id).Style(style.Radius(radiusControl), style.Margin(0, 0, cardBelow, 0), style.NoShrink(true), style.Dynamic(func() style.Attr {
		if a.isOpen(c) {
			return cardOpen
		}
		return style.Background(faded.Get())
	})).Children(fill)
}

// stateGround is the ground of a card in a state, and one that draws nothing
// for an idle card.
func (a *App) stateGround(state cardState) style.Color {
	switch state {
	case cardRunning:
		return a.look.runningSoft
	case cardDone:
		return a.look.doneSoft
	case cardFailed:
		return a.look.failedSoft
	}
	return noGround
}

// noGround is the ground of an idle card.
var noGround = style.RGBA(0, 0, 0, 0)

// stateInk is the color of a card's state, and of muted text for an idle card.
func (a *App) stateInk(state cardState) style.Color {
	switch state {
	case cardRunning:
		return a.look.running
	case cardDone:
		return a.look.done
	case cardFailed:
		return a.look.failed
	}
	return a.look.muted
}

// sideButton builds a card as the person reads it: a button that opens the
// conversation.
func (a *App) sideButton(c sideCard) {
	b := ui.ButtonBase().Key("open").Style(style.Padding(rowPadY, rowPad), style.Radius(radiusControl), style.FontSize(sizeUI),
		style.Dynamic(func() style.Attr {
			if a.isOpen(c) {
				return overOpen
			}
			return overShut
		}))
	b.Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.MinWidth(0)).Children(func() {
			ui.Row().Style(style.Height(titleTall), style.Gap(headGap)).Children(func() {
				a.sideMark(c)
				a.sideTitle(c)
				a.sideAge(c)
			})
			a.sideUnder(c)
		})
	})
	a.rowMenu(b, c.id)
	b.OnClick(func() { a.open(c.id) })
}

// sideField builds a card whose title is edited: the field stands where the
// title was, and the lines under it stay.
func (a *App) sideField(c sideCard) {
	ui.Column().Style(style.Padding(renameTop, 0, rowPadY, 0), style.MinHeight(cardLeast)).Children(func() {
		ui.Row().Style(style.Height(renameTall), style.NoShrink(true), style.Padding(0, rowPad), style.Gap(headGap), style.Margin(0, 0, -renameOver-underGap, 0)).Children(func() {
			a.sideMark(c)
			field := ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Padding(0, renameSide), style.Margin(0, -renameSide))
			a.floating(field, radiusControl-2).Children(func() { a.renameField().Style(style.Grow(1)) })
		})
		ui.Column().Style(style.Padding(0, rowPad)).Children(func() { a.sideUnder(c) })
	})
}

// sideMark builds the mark of a card's state in the column before its title,
// which is there in every state so that the title never moves.
func (a *App) sideMark(c sideCard) {
	ui.Box().Style(style.Width(headIcon), style.Height(headIcon), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		ui.DynamicOn(func() cardState { return c.facts.Get().state }, a.stateMark)
	})
}

// stateMark builds the mark of a state: a ring that pulses, a tick or a dot,
// each with the state's word, so that color alone never tells it. An idle card
// has none.
func (a *App) stateMark(state cardState) {
	ink, mark := a.stateInk(state), ui.Element{}
	switch state {
	case cardRunning:
		mark = ui.Box().Style(style.Width(ringSize), style.Height(ringSize)).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Border(r, ink.Alpha(pulseAt(p.Now())), ringLine, ringSize/2)
			pulseNext(p)
		})
	case cardDone:
		mark = ui.Box().Style(style.Width(tickRound), style.Height(tickRound), style.Radius(tickRound/2.0), style.Background(ink), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Icon(iconTick).Style(style.Width(tickSize), style.Height(tickSize), style.TextColor(a.look.chrome))
		})
	case cardFailed:
		mark = ui.Box().Style(style.Width(failSize), style.Height(failSize), style.Radius(failSize/2.0), style.Background(ink))
	default:
		return
	}
	mark.Label(cardWords[state])
}

// sideTitle builds a card's title, which is stronger while the card has
// something to say or is the open one.
func (a *App) sideTitle(c sideCard) {
	strong := func() bool { return a.isOpen(c) || c.facts.Get().state != cardIdle }
	ui.Text(func() string { return c.facts.Get().title }).
		Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0), style.When(strong, style.TextColor(a.look.text), style.FontWeight(style.Weight(weightMedium))))
}

// sideAge builds a card's age, which follows the clock and the list: how long
// its Run has gone, or how long ago the conversation last changed. The smallest
// card says its state in the age's color too.
func (a *App) sideAge(c sideCard) {
	told := func() bool { return viewSize.value(a.prefs.Get()) == sizeMinimal && c.facts.Get().state != cardIdle }
	ink := func() style.Color {
		if told() {
			return a.stateInk(c.facts.Get().state)
		}
		return a.look.muted
	}
	ui.Text(func() string {
		c.tick.Get()
		a.sessions.Get()
		since := c.facts.Get().since
		if since.IsZero() {
			return ""
		}
		return age(a.cfg.Now().Sub(since))
	}).Style(style.FontSize(sizeCaption), style.TextColor(ink), style.SingleLine(true), style.NoShrink(true), style.FontFeatures("tnum"),
		style.When(told, style.FontWeight(style.Weight(weightMedium))))
}

// sideUnder builds the lines under a card's title, in line with it.
func (a *App) sideUnder(c sideCard) {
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
				a.sideLine(i, line, a.stateInk(now.state))
			}
		}
	})
}

// sideLine builds the line at a place under a card's title, with what stands at
// its end. ink is the color of the card's state.
func (a *App) sideLine(at int, line cardLine, ink style.Color) {
	over := float32(underGap)
	look := style.Of(style.FontSize(sizeCaption), style.TextColor(a.look.muted), style.SingleLine(true))
	switch line.kind {
	case linePlace:
		over -= placeRaise
		look = style.Of(style.FontSize(sizeFolder), style.TextColor(a.look.muted), style.SingleLine(true))
	case lineState:
		look = style.Of(style.FontSize(sizeCaption), style.TextColor(ink), style.FontWeight(style.Weight(weightMedium)), style.SingleLine(true))
	case lineText:
		look = style.Of(style.FontSize(sizeCaption), style.TextColor(a.look.text2), style.MaxLines(textLines))
	}
	ui.Row().Key(at).Style(style.Margin(over, 0, 0, rowIndent), style.Gap(gapTight), style.NoShrink(true)).Children(func() {
		ui.Text(line.text).Style(look, style.LineHeight(lineTall), style.Grow(1), style.MinWidth(0))
		if line.end != "" {
			ui.Text(line.end).Style(style.FontSize(sizeCaption), style.TextColor(a.look.muted), style.SingleLine(true), style.NoShrink(true), style.FontFeatures("tnum"))
		}
	})
}
