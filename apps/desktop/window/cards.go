package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The places a card stands in: the right sidebar, and over the composer.
const (
	placeSidebar  = "sidebar"
	placeComposer = "composer"
)

// The sizes of a card: one figure, the figure with its picture, and all the
// card has to say.
const (
	cardSmall  = "small"
	cardMedium = "medium"
	cardLarge  = "large"
)

// cardPlaces and cardSizes are the values a CardPref takes.
var (
	cardPlaces = []string{placeSidebar, placeComposer}
	cardSizes  = []string{cardSmall, cardMedium, cardLarge}
)

// cardContext names the card of the model's Context.
const cardContext = "context"

// The measures of a card, in points.
const (
	// cardPadX and cardPadY are the room inside a card, and cardHead is the
	// height of its first line.
	cardPadX = 12
	cardPadY = 10
	cardHead = 16
	// cardLow is the height of a small card, and cardHalf its width: two of
	// them fill a row of the sidebar.
	cardLow  = 88
	cardHalf = (overviewWidth - 2*overviewPad - overviewGap) / 2
	// smallPad is the room left and right in a small card over the composer.
	smallPad = 10
	// sizeCardFigure is the figure of a small card.
	sizeCardFigure = 26
	// trackFigure sets the figure of a small card tight.
	trackFigure = -0.4
)

// CardPref is where the person put a card, and the size they gave it.
type CardPref struct {
	// Name is the card.
	Name string `json:"name"`
	// Place is "sidebar" or "composer".
	Place string `json:"place"`
	// Size is "small", "medium" or "large".
	Size string `json:"size"`
}

// knownCards are the cards with a place and a size the window knows.
func knownCards(cards []CardPref) []CardPref {
	return slices.DeleteFunc(cards, func(c CardPref) bool {
		return !slices.Contains(cardPlaces, c.Place) || !slices.Contains(cardSizes, c.Size)
	})
}

// card is where a card stands and its size: large and in the sidebar until
// the person says otherwise.
func (p Prefs) card(name string) CardPref {
	for _, c := range p.Cards {
		if c.Name == name {
			return c
		}
	}
	return CardPref{Name: name, Place: placeSidebar, Size: cardLarge}
}

// setCard keeps where the person put a card and the size they gave it. A
// card that goes to the sidebar opens it, so that the card stays in view.
func (a *App) setCard(card CardPref) {
	p := a.prefs.Peek()
	before := p.card(card.Name)
	p.Cards = slices.DeleteFunc(slices.Clone(p.Cards), func(c CardPref) bool { return c.Name == card.Name })
	p.Cards = append(p.Cards, card)
	a.setPrefs(p)
	if card.Place == placeSidebar && before.Place != placeSidebar {
		a.overviewShown.Set(true)
	}
}

// cardEdge is the look of every card: a line around it and no ground.
var cardEdge = s.Of(s.Radius(radiusControl), s.BorderWidth(1), s.BorderColor(colors.line2))

// cardShape is the shape of a card of one size in one place. A small card
// over the composer is one line.
func cardShape(card CardPref) s.Attr {
	switch {
	case card.Size != cardSmall:
		return s.Of(cardEdge, s.Padding(cardPadY, cardPadX))
	case card.Place == placeComposer:
		return s.Of(cardEdge, s.Height(controlHeight), s.Padding(0, smallPad))
	default:
		return s.Of(cardEdge, s.Width(cardHalf), s.Height(cardLow), s.Padding(cardPadY, cardPadX))
	}
}

// cardFace is what a card is made of: label names it to a screen reader,
// body builds what it shows, and details what a click opens beside it, which
// closes as open is cleared.
type cardFace struct {
	label   string
	body    func()
	details func(open *ui.Signal[bool])
}

// cardButton builds a card: a click opens its details, and a right click the
// menu of its size and its place.
func (a *App) cardButton(card CardPref, face cardFace) {
	open := ui.NewSignal(false)
	b := ui.ButtonBase().Key("card-"+card.Name).Label(face.label).Style(cardShape(card), s.When(open, s.Background(a.look.fill)), ground)
	b.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(face.body)
	})
	b.OnClick(func() { open.Set(!open.Peek()) })
	b.PopoverMenu(func(m *ui.Menu) { a.cardMenu(m, card) })
	beside := ui.Placement{Side: ui.SideLeft, Align: s.Start, Offset: panelGap}
	if card.Place == placeComposer {
		beside = ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: panelGap}
	}
	ui.PopoverBase(b, open, func(panel ui.Element) {
		a.floating(panel, radiusBlock).Style(s.Padding(panelPad), s.Width(detailsWidth))
		face.details(open)
	}, beside)
}

// cardMenu fills the menu of a card: its three sizes, and the way to the
// other place.
func (a *App) cardMenu(m *ui.Menu, card CardPref) {
	menuLook(m)
	for i, name := range []string{"Small", "Medium", "Large"} {
		size := cardSizes[i]
		m.Item(name).Radio(card.Size == size).OnClick(func() {
			a.setCard(CardPref{Name: card.Name, Place: card.Place, Size: size})
		})
	}
	m.Separator()
	label, place := "Move over the composer", placeComposer
	if card.Place == placeComposer {
		label, place = "Move to the sidebar", placeSidebar
	}
	m.Item(label).OnClick(func() {
		a.setCard(CardPref{Name: card.Name, Place: place, Size: card.Size})
	})
}

// cardTitle builds the first line of a card: its name, and at its end a fact
// in the color ink.
func (a *App) cardTitle(title string, fact func() string, ink s.Color) {
	ui.Row().Style(s.Height(cardHead), s.NoShrink(true), s.Gap(gapLoose)).Children(func() {
		ui.Text(title).Style(s.FontSize(sizeCaption), s.TextColor(a.look.text2), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		ui.Text(fact).Style(s.FontSize(sizeCaption), s.TextColor(ink), s.SingleLine(true), s.FontFeatures("tnum"))
	})
}

// cardsOver builds the cards the person put over the composer, of the sizes
// given, while a conversation is open.
func (a *App) cardsOver(sizes ...string) {
	type docked struct {
		cv   *conversation
		card CardPref
	}
	ui.DynamicOn(func() docked { return docked{a.conv(), a.prefs.Get().card(cardContext)} }, func(d docked) {
		if d.cv == nil || d.card.Place != placeComposer || !slices.Contains(sizes, d.card.Size) {
			return
		}
		// A row keeps a small card as wide as what it says.
		line := ui.Column
		if d.card.Size == cardSmall {
			line = ui.Row
		}
		line().Children(func() { a.contextCard(d.cv, d.card) })
	})
}
