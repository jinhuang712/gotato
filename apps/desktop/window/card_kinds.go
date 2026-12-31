package window

import (
	"slices"
	"sync"

	"github.com/egoist/mygo/ui"
)

// Panel cards live in the right sidebar. Composer cards and tags sit above the input.
const (
	placeSidebar  = "sidebar"
	placeComposer = "composer"
)

// Panel cards use all three sizes. Above the composer, the saved small
// size means a Composer tag, and the large size means a full-width Composer card.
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

// sizeNames are the panel card labels, and sizeKeys the keys
// that choose them there.
var (
	sizeNames = map[string]string{cardSmall: "Small", cardMedium: "Medium", cardLarge: "Large"}
	sizeKeys  = map[string]ui.Key{cardSmall: ui.KeyS, cardMedium: ui.KeyM, cardLarge: ui.KeyL}
)

// The cards: the model's Context, the Agent's progress, the files the
// conversation changed or read, its background tasks, what it cost, how the
// prompt cache did, how fast the model replied, the tokens its requests took, the
// extensions and sources it used, and the shared MCP servers.
const (
	cardContext    = "context"
	cardProgress   = "progress"
	cardFiles      = "files"
	cardTasks      = "tasks"
	cardCost       = "cost"
	cardCache      = "cache"
	cardSpeed      = "speed"
	cardTokens     = "tokens"
	cardExtensions = "extensions"
	cardSources    = "sources"
	cardMCP        = "mcp"
)

// cardKind is all the window knows of a card by its name: a row of the deck. A
// new card is one row, and every part of it is asked for there.
type cardKind struct {
	// name is what the preferences keep the card by, title and icon what the
	// person knows it by.
	name, title string
	icon        *ui.SVG
	// place and size are where it stands and how large it is until the person
	// says otherwise.
	place, size string
	// speaks reports whether it has something to say of the open conversation. A
	// binding that calls it follows what the card reads. A nil function means
	// the card can show notKnown until its first reading.
	speaks func(a *App) bool
	// body builds what it shows at its size. cv is nil while there is no Session,
	// which only a card that always shows is asked for.
	body func(a *App, cv *conversation, card CardPref)
	// tall is the height of what it shows under its title when it is medium or
	// large and as wide as wide, and line the width of what it says over the
	// composer when it is small.
	tall func(a *App, card CardPref, wide float32) float32
	line func(a *App) float32
	// page is what a click on it opens.
	page cardPage
}

// always reports whether the card shows whatever there is to say.
func (k cardKind) always() bool { return k.speaks == nil }

// keptDeck is what cardDeck made at its first call.
var keptDeck struct {
	once  sync.Once
	cards []cardKind
}

// cardDeck is every card, in the order they stand in. It is made at the first
// call and not as the program starts, since what a card shows leads back to it.
func cardDeck() []cardKind {
	keptDeck.once.Do(func() {
		keptDeck.cards = []cardKind{
			contextCard(), progressCard(), filesCard(), tasksCard(), costCard(), cacheCard(), speedCard(), tokensCard(),
			usedList{cardExtensions, "Extensions", iconModels, (*ledgerView).usedExtensions}.kind(),
			usedList{cardSources, "Sources", iconSources, (*ledgerView).usedSources}.kind(),
			mcpCard(),
		}
	})
	return keptDeck.cards
}

// cardOf is the card of a name, and one with no name for a name that is none.
func cardOf(name string) cardKind {
	for _, kind := range cardDeck() {
		if kind.name == name {
			return kind
		}
	}
	return cardKind{}
}

func knownCard(name string) bool { return cardOf(name).name != "" }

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
		return !knownCard(c.Name) || !slices.Contains(cardPlaces, c.Place) || sizeNames[c.Size] == ""
	})
	for i, c := range known {
		known[i] = c.in(c.Place)
	}
	return known
}

// card is where a card stands and its size: as the person left it, or as it
// starts.
func (p Prefs) card(name string) CardPref {
	if i := slices.IndexFunc(p.Cards, named(name)); i >= 0 {
		return p.Cards[i]
	}
	kind := cardOf(name)
	return CardPref{Name: name, Place: kind.place, Size: kind.size}
}
