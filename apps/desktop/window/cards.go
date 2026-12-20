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

// cardPlaces are the places a card stands in, and cardSizes the sizes it has
// in each: over the composer it is one line, or open.
var (
	cardPlaces = []string{placeSidebar, placeComposer}
	cardSizes  = map[string][]string{
		placeSidebar:  {cardSmall, cardMedium, cardLarge},
		placeComposer: {cardSmall, cardLarge},
	}
)

// sizeNames are the sizes in the words of a card's menu, and sizeKeys the keys
// that choose them there.
var (
	sizeNames = map[string]string{cardSmall: "Small", cardMedium: "Medium", cardLarge: "Large"}
	sizeKeys  = map[string]ui.Key{cardSmall: ui.KeyS, cardMedium: ui.KeyM, cardLarge: ui.KeyL}
)

// The cards: the model's Context, the Agent's progress, the files the
// conversation changed, its background tasks, what it cost, how the prompt
// cache did, how fast the model replied, the files, extensions and sources it used, and the shared MCP servers.
const (
	cardContext    = "context"
	cardProgress   = "progress"
	cardChanged    = "changed"
	cardTasks      = "tasks"
	cardCost       = "cost"
	cardCache      = "cache"
	cardSpeed      = "speed"
	cardFiles      = "files"
	cardExtensions = "extensions"
	cardSources    = "sources"
	cardMCP        = "mcp"
)

// cardNames are the cards, in the order they stand in.
var cardNames = []string{cardContext, cardProgress, cardChanged, cardTasks, cardCost, cardCache, cardSpeed, cardFiles, cardExtensions, cardSources, cardMCP}

// usageCards are the cards of what the conversation cost and used. They start
// small, so that they stand two to a row.
var usageCards = []string{cardCost, cardCache, cardSpeed, cardFiles, cardExtensions, cardSources}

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
	// cardBand is the height a small card leaves its figure: what is left of
	// cardLow under the padding, the title and one line under the figure. The
	// figure stands at the foot of the band, so that it is at one height in
	// every card whether a line follows it or not.
	cardBand = cardLow - 2*cardPadY - 2*cardHead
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
	// Size is "small", "large", or in the sidebar "medium".
	Size string `json:"size"`
}

// in is the card in a place, at its size if it has that one there. A medium
// card becomes one line over the composer, which tells the same.
func (c CardPref) in(place string) CardPref {
	c.Place = place
	if !slices.Contains(cardSizes[place], c.Size) {
		c.Size = cardSmall
	}
	return c
}

// knownCards are the cards with a name, a place and a size the window knows.
func knownCards(cards []CardPref) []CardPref {
	known := slices.DeleteFunc(cards, func(c CardPref) bool {
		return !slices.Contains(cardNames, c.Name) || !slices.Contains(cardPlaces, c.Place) || sizeNames[c.Size] == ""
	})
	for i, c := range known {
		known[i] = c.in(c.Place)
	}
	return known
}

// card is where a card stands and its size. Until the person says otherwise
// it is large, or small for the usageCards, and the progress stands
// over the composer and any other card in the sidebar.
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
	size := cardLarge
	if name == cardMCP {
		size = cardMedium
	} else if slices.Contains(usageCards, name) {
		size = cardSmall
	}
	return CardPref{Name: name, Place: place, Size: size}
}

// setCard keeps where the person put a card and the size they gave it. A
// card that goes to the sidebar opens it, so that the card stays in view.
func (a *App) setCard(card CardPref) {
	p := a.prefs.Peek()
	before := p.card(card.Name)
	p.Cards = p.layout()
	p.Cards[slices.IndexFunc(p.Cards, named(card.Name))] = card
	a.setPrefs(p)
	if card.Place == placeSidebar && before.Place != placeSidebar {
		a.overviewShown.Set(true)
	}
}

// cardEdge is the look of every card: a line around it and no ground.
var cardEdge = s.Of(s.Radius(radiusControl), s.BorderWidth(1), s.BorderColor(colors.line2))

// cardPad is the room inside a card of one size in one place.
func cardPad(card CardPref) s.Attr {
	if card.Size == cardSmall && card.Place == placeComposer {
		return s.Padding(0, smallPad)
	}
	return s.Padding(cardPadY, cardPadX)
}

// cardFace is what a card is made of: label names it to a screen reader,
// body builds what it shows, and details what a click opens beside it, which
// closes as open is cleared.
type cardFace struct {
	label   string
	body    func()
	details func(open *ui.Signal[bool])
}

// face is what a card of the open conversation is made of.
func (a *App) face(cv *conversation, card CardPref) cardFace {
	switch card.Name {
	case cardProgress:
		return a.progressCard(card)
	case cardChanged:
		return a.filesCard(card)
	case cardTasks:
		return a.tasksCard(card)
	case cardMCP:
		return cardFace{label: "MCP servers card", body: func() { a.mcpCard(card) }}
	case cardCost:
		return a.costCard(card)
	case cardCache:
		return a.cacheCard(card)
	case cardSpeed:
		return a.speedCard(card)
	case cardFiles, cardExtensions, cardSources:
		return a.listedCard(card)
	default:
		return a.contextCard(cv, card)
	}
}

// cardInside builds what a card of the open conversation shows, inside its
// edge.
func (a *App) cardInside(card CardPref) {
	ui.Column().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill), cardPad(card), cardFades).Children(func() {
		if cv := a.conv(); cv != nil {
			a.face(cv, card).body()
		}
	})
}

// cardFades has what a card shows at one size fade into what it shows at the
// next.
var cardFades = s.Of(s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: fadeMotion, Opacity: true}))

// lookOf is the card as its look has it: a large card looks the same in both
// places, so that nothing in it changes on the way.
func lookOf(card CardPref) CardPref {
	if card.Size != cardSmall {
		card.Place = ""
	}
	return card
}

// cardsIn builds the cards of a place, each where it stands. The place is as
// high as they are and the gap under them, and takes no room when it has none.
func (a *App) cardsIn(place string) {
	field := ui.Box().Key("cards-"+place).Style(s.NoShrink(true), s.Margin(0, 0, -overviewGap, 0))
	a.lift.fields[place] = field
	size := field.Size()
	spots := ui.NewMemoFunc(func() []cardSpot {
		room := size.Get().Width
		if room == 0 {
			room = columnWidth
		}
		return a.spots(place, a.arranged(), room)
	}, slices.Equal)
	var moved func()
	if place == placeComposer {
		moved = a.composerMoved
	}
	a.growsTo(field, func() float32 { return heightOf(spots.Get()) }, moved)
	field.Children(func() {
		type standing struct{ conv, name string }
		ui.For(func() []standing {
			var out []standing
			for _, spot := range spots.Get() {
				out = append(out, standing{a.convID(), spot.card.Name})
			}
			return out
		}, func(c standing) standing { return c }, func(c standing) { a.cardCell(c.name, spots) })
	})
}

// heightOf is the height of a place: that of its cards, and the gap under
// them.
func heightOf(spots []cardSpot) float32 {
	tall := float32(0)
	for _, spot := range spots {
		tall = max(tall, spot.box.Y+spot.box.H+overviewGap)
	}
	return tall
}

// growsTo gives a place its height, which moves as its cards do and jumps as
// another conversation opens. moved, when there is one, is told of each frame
// the height moves in, and not of a jump.
func (a *App) growsTo(field ui.Element, tall func() float32, moved func()) {
	type grown struct {
		conv string
		read bool
		tall float32
	}
	height := ui.NewAnimated(tall(), sizeMotion)
	moves := false
	ui.Watch(func() grown {
		cv := a.conv()
		return grown{a.convID(), cv != nil && cv.read.Get(), tall()}
	}, func(is, was grown) {
		moves = is.conv == was.conv && was.read
		if !moves {
			height.Jump(is.tall)
			return
		}
		if a.lift.name.Peek() != "" {
			height.Animate(is.tall, cardMotion)
			return
		}
		height.Set(is.tall)
	})
	field.Style(s.Height(height.Get))
	if moved != nil {
		// [IMPORTANT] the cards over the composer take their room from the foot of the stream, frame by frame as they grow: without it a message at the top of the view rises and falls back.
		ui.Watch(height.Get, func(float32, float32) {
			if moves {
				moved()
			}
		})
	}
}

// cardMatch tells a card from the others as it goes from one place to
// another.
type cardMatch struct{ conv, name string }

// cardCell builds a card where it stands: a click opens its details, a right
// click the menu of its size and its place, a drag takes it elsewhere, and its
// corner resizes it. It has the window's ground, so that a card passes over
// another and not through it.
func (a *App) cardCell(name string, spots ui.Reader[[]cardSpot]) {
	spot := lastSpot(name, spots)
	cell := ui.Box().Key("cell-"+name).Group().Style(s.Position(s.Absolute), cardEdge, s.Overflow(s.Clip), s.Background(a.look.canvas), s.Enter(s.Opacity(0)),
		s.Dynamic(func() s.Attr {
			at := spot.Get()
			wide := s.Width(at.box.W)
			if at.card.Size != cardSmall {
				wide = s.Width(s.Fill)
			}
			return s.Of(s.Left(at.box.X), s.Top(at.box.Y), wide, s.Height(at.box.H))
		}), s.Dynamic(a.cardMoves(name)))
	a.lift.cells[name] = cell
	cell.Children(func() {
		// The toolkit draws a copy of what is dragged under the pointer, which
		// is this box: it is clear while the window draws the card itself.
		inside := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.When(func() bool { return a.lift.name.Get() == name }, s.Opacity(0)))
		inside.OnDragging(func(on bool) {
			if !on {
				a.endDrag(name)
			}
		})
		inside.DragFrom(func() any { return a.pickUp(name) }).Children(func() {
			card := ui.NewMemo(func() CardPref { return spot.Get().card })
			a.cardButton(card)
			ui.Show(func() bool { return name != cardContext || !a.folded(card.Get()) }, func() { a.cardCorner(card) })
		})
	})
}

// lastSpot follows the spot of a card, and keeps the last one as the card
// leaves.
func lastSpot(name string, spots ui.Reader[[]cardSpot]) ui.Reader[cardSpot] {
	last, _ := spotOf(spots.Peek(), name)
	return ui.NewMemo(func() cardSpot {
		if at, ok := spotOf(spots.Get(), name); ok {
			last = at
		}
		return last
	})
}

// cardMoves is how a card moves: it flies from one place to the other, makes
// room for a dragged one, and while it is dragged its spot, filled faintly,
// fades in where it is.
func (a *App) cardMoves(name string) func() s.Attr {
	match := cardMatch{a.convID(), name}
	flies := ui.Animate(&ui.Transition{Animation: sizeMotion, Position: true, Size: true, Match: match})
	yields := ui.Animate(&ui.Transition{Animation: cardMotion, Position: true, Size: true, Match: match})
	stays := s.Of(ui.Animate(&ui.Transition{Animation: cardMotion, Position: true, Size: true, Opacity: true}), s.Background(a.look.fill), s.BorderColor(s.Transparent))
	return func() s.Attr {
		switch a.lift.name.Get() {
		case "":
			return flies
		case name:
			return stays
		default:
			return yields
		}
	}
}

// cardButton builds what a card shows and what opens from it.
func (a *App) cardButton(card ui.Reader[CardPref]) {
	open := ui.NewSignal(false)
	now := card.Peek()
	face := a.face(a.conv(), now)
	b := ui.ButtonBase().Key("card-"+now.Name).Label(face.label).Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(radiusControl), s.When(open, s.Background(a.look.fill)),
		s.When(func() bool { return a.onRow.Get() == "" }, ground))
	b.Children(func() { ui.DynamicOn(func() CardPref { return lookOf(card.Get()) }, a.cardInside) })
	a.contextMenu(b, func(m *letterMenu) { a.cardMenu(m, card.Peek()) })
	switch now.Name {
	case cardContext:
		b.OnClick(func() { a.openContextAt("") })
		return
	case cardMCP:
		b.OnClick(func() {
			a.settingsPage.Set(pageMCP)
			a.ToggleSettings()
		})
		return
	}
	b.OnClick(func() { open.Set(!open.Peek()) })
	beside := ui.Placement{Side: ui.SideLeft, Align: s.Start, Offset: panelGap}
	if now.Place == placeComposer {
		beside = ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: panelGap}
	}
	a.popover(b, open, func(panel ui.Element) {
		a.floating(panel, radiusPanel).Style(s.Padding(panelPad), s.Width(detailsWidth))
		face.details(open)
	}, beside)
}

// cardMenu fills the menu of a card: the sizes it has where it stands, which
// are off while it stands as one line for want of room, and the way to the
// other place.
func (a *App) cardMenu(m *letterMenu, card CardPref) {
	if card.Name == cardProgress {
		c := ui.Current()
		steps := a.semantic().Steps
		m.Item("Copy checklist", ui.KeyC).Icon(menuChecklist).OnClick(func() { c.WriteClipboard(progressMarkdown(steps)) })
		m.Separator()
	}
	for _, size := range cardSizes[card.Place] {
		m.Item(sizeNames[size], sizeKeys[size]).Radio(card.Size == size).Disabled(a.folded(card)).OnClick(func() {
			a.setCard(CardPref{Name: card.Name, Place: card.Place, Size: size})
		})
	}
	m.Separator()
	if card.Place == placeComposer {
		m.Item("Move to the sidebar", ui.KeyV).Icon(iconOverview).OnClick(func() { a.setCard(card.in(placeSidebar)) })
	} else {
		m.Item("Move over the composer", ui.KeyV).OnClick(func() { a.setCard(card.in(placeComposer)) })
	}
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
// under it one figure in the color ink, and what it is of, at the foot of a
// band of cardBand, with any line the caller builds under the band. The figure is never
// cut: when the room is short the unit gives way, and is left out. A figure
// that is still too wide was to be written in a scaled form (12k, 1.2M) by its
// caller, as thousands does.
func (a *App) cardFigure(title, figure, of string, ink s.Color) {
	a.cardTitle(title, func() string { return "" }, a.look.muted)
	a.cardNumber(figure, of, ink)
}

// cardNumber draws the figure band beneath a small card heading.
func (a *App) cardNumber(figure, of string, ink s.Color) {
	figureStyle := s.Of(s.FontSize(sizeCardFigure), s.FontWeight(s.Weight(weightMedium)), s.LetterSpacing(trackFigure), s.FontFeatures("tnum"))
	if !figureFits(figure, of, figureStyle) {
		of = ""
	}
	ui.Column().Style(s.Height(cardBand), s.NoShrink(true), s.Justify(s.End)).Children(func() {
		ui.Row().Style(s.Gap(gapTight), s.NoShrink(true), s.Align(s.Baseline)).Children(func() {
			ui.Text(figure).Style(figureStyle, s.TextColor(ink), s.SingleLine(true), s.NoShrink(true))
			if of != "" {
				ui.Text(of).Style(s.FontSize(sizeUI), s.TextColor(a.look.muted), s.SingleLine(true), s.NoShrink(true))
			}
		})
	})
}

// figureFits tells whether a figure in a style and the unit after it stand in
// the width of a small card.
func figureFits(figure, of string, style s.Attr) bool {
	wide := ui.ShapeText(figure, style, 0).Width
	if of != "" {
		wide += gapTight + textWidth(of, sizeUI)
	}
	return wide <= cardHalf-2*cardPadX
}
