package window

import (
	"slices"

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
// conversation changed or read, its background tasks, what it cost, how the
// prompt cache did, how fast the model replied, the extensions and sources it
// used, and the shared MCP servers.
const (
	cardContext    = "context"
	cardProgress   = "progress"
	cardFiles      = "files"
	cardTasks      = "tasks"
	cardCost       = "cost"
	cardCache      = "cache"
	cardSpeed      = "speed"
	cardExtensions = "extensions"
	cardSources    = "sources"
	cardMCP        = "mcp"
)

// cardNames are the cards, in the order they stand in.
var cardNames = []string{cardContext, cardProgress, cardFiles, cardTasks, cardCost, cardCache, cardSpeed, cardExtensions, cardSources, cardMCP}

// usageCards are the cards of what the conversation cost and used. They start
// small, so that they stand two to a row.
var usageCards = []string{cardCost, cardCache, cardSpeed, cardExtensions, cardSources}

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
