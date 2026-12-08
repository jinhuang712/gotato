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

// The cards: the model's Context, and the Agent's progress.
const (
	cardContext  = "context"
	cardProgress = "progress"
)

// cardNames are the cards, in the order they stand in.
var cardNames = []string{cardContext, cardProgress}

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

// card is where a card stands and its size. Until the person says otherwise
// it is large, and the progress stands over the composer and any other card
// in the sidebar.
func (p Prefs) card(name string) CardPref {
	for _, c := range p.Cards {
		if c.Name == name {
			return c
		}
	}
	place := placeSidebar
	if name == cardProgress {
		place = placeComposer
	}
	return CardPref{Name: name, Place: place, Size: cardLarge}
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
// over the composer is one line, and in a line too long for its cards the
// progress gives way, since the Agent's step is as long as it wrote it.
func cardShape(card CardPref) s.Attr {
	switch {
	case card.Size != cardSmall:
		return s.Of(cardEdge, s.Width(s.Fill), s.Padding(cardPadY, cardPadX))
	case card.Place == placeComposer:
		return s.Of(cardEdge, s.Height(controlHeight), s.Padding(0, smallPad), s.MinWidth(0), s.NoShrink(card.Name != cardProgress))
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

// cardFigure builds what a small card of the sidebar shows: its name, and
// under it one figure in the color ink, and what it is of.
func (a *App) cardFigure(title, figure, of string, ink s.Color) {
	a.cardTitle(title, func() string { return "" }, a.look.muted)
	ui.Spacer()
	ui.Row().Style(s.Gap(gapTight), s.NoShrink(true), s.Align(s.Baseline)).Children(func() {
		ui.Text(figure).Style(s.FontSize(sizeCardFigure), s.FontWeight(s.Weight(weightMedium)), s.LetterSpacing(trackFigure), s.TextColor(ink), s.SingleLine(true))
		ui.Text(of).Style(s.FontSize(sizeUI), s.TextColor(a.look.muted), s.SingleLine(true), s.MinWidth(0))
	})
}

// cardStands reports whether a card stands in a place in one of the sizes,
// and has something to say: the progress says nothing while the Agent
// reported no step.
func (a *App) cardStands(name, place string, sizes []string) bool {
	card := a.prefs.Get().card(name)
	if a.conv() == nil || card.Place != place || !slices.Contains(sizes, card.Size) {
		return false
	}
	return name != cardProgress || len(a.semantic().Steps) > 0
}

// cardsIn builds the cards that stand in a place in one of the sizes, while
// there is one. A medium or large card takes a line of its own, and small ones
// stand side by side.
func (a *App) cardsIn(place string, sizes ...string) {
	stands := func(name string) bool { return a.cardStands(name, place, sizes) }
	ui.Show(func() bool { return slices.ContainsFunc(cardNames, stands) }, func() {
		// The small cards over the composer keep to one line.
		wraps := place == placeSidebar || !slices.Contains(sizes, cardSmall)
		ui.Row().Style(s.Wrap(wraps), s.Gap(overviewGap), s.Align(s.Start), s.NoShrink(true)).Children(func() {
			for _, name := range cardNames {
				ui.Show(func() bool { return stands(name) }, func() { a.card(name) })
			}
		})
	})
}

// card builds a card of the open conversation, and builds it anew as another
// conversation opens or the person gives it another size.
func (a *App) card(name string) {
	type drawn struct {
		cv   *conversation
		card CardPref
	}
	ui.DynamicOn(func() drawn { return drawn{a.conv(), a.prefs.Get().card(name)} }, func(d drawn) {
		switch {
		case d.cv == nil:
		case name == cardProgress:
			a.progressCard(d.card)
		default:
			a.contextCard(d.cv, d.card)
		}
	})
}
