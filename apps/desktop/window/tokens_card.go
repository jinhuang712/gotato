package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// tokensTitle names the card of the tokens.
const tokensTitle = "Tokens"

// tokenFacts is how many lines the large card has under the kinds.
const tokenFacts = 2

// iconTokens is the icon of the tokens.
var iconTokens = icon(`<path d="M8 2.2 13.1 5v6L8 13.8 2.9 11V5z"/><path d="M5.8 6.4h4.4M8 6.4v4"/>`)

// tokensCard is the card of the tokens that the requests of the conversation took,
// whatever they cost: the total over what each of the last requests took, the kinds
// from the medium size on, and in the large one how many requests there were. A
// click opens the table of the requests.
func tokensCard() cardKind {
	return cardKind{
		name: cardTokens, title: tokensTitle, icon: iconTokens, place: placeSidebar, size: cardSmall,
		speaks: func(a *App) bool { return len(a.usage.cost.Get().requests) > 0 },
		body: func(a *App, _ *conversation, card CardPref) {
			ui.DynamicOn(a.usage.cost.Get, func(series *costSeries) { a.cards.tokensFace(card, series) })
		},
		tall: func(a *App, card CardPref, wide float32) float32 { return tokensBody(card, wide, a.usage.cost.Get()) },
		line: func(a *App) float32 {
			return textWidth(tokensTitle, sizeCaption) + gapLoose + textWidth(thousands(a.usage.cost.Get().tokens.all()), sizeCaption)
		},
		page: usagePage(),
	}
}

// tokensFace builds what the card of the tokens shows at its size.
func (v *cardsView) tokensFace(card CardPref, series *costSeries) {
	total := thousands(series.tokens.all())
	switch {
	case len(series.requests) == 0:
	case card.Size == cardMedium:
		headLine(tokensTitle, totalFigure(total))
		rows := tokenRows(series.tokens)
		besideHundred(series.tokens.parts(series.tokens.held()), func() { table(mediumGrid.look(rows), 0, rows) })
	case card.Size == cardLarge:
		headLine(tokensTitle, totalFigure(total))
		v.tokensWhole(series)
	case card.Place == placeComposer:
		lineFaceWith(tokensTitle, func() { figures(total, colors.text) })
	default:
		cardFigure(tokensTitle, total, "", colors.text)
		cardFoot(func() {
			tokensSky(series, func(t tokenCounts) []squarePart { return []squarePart{{float64(t.all()), colors.running}} }).build(&v.a.room, lowSkySquares)
		})
	}
}

// tokensWhole builds what each of the last requests took, the kinds of token, and
// how many requests there were: one under the other, or in three columns where the
// room is wide.
func (v *cardsView) tokensWhole(series *costSeries) {
	sky := func() ui.Element {
		return tokensSky(series, func(t tokenCounts) []squarePart {
			// The input that was not cached stands on the baseline, where a miss
			// of the cache shows.
			return t.parts([]tokenKind{tokenFresh, tokenWrite, tokenHit, tokenOutput})
		}).build(&v.a.room, skySquares)
	}
	kinds, facts := tokenRows(series.tokens), series.requestFacts()
	wideBox(v.placeGrid(cardTokens), func(g grid) {
		if g.columns == 1 {
			sky().Style(s.Margin(curveOver, 0, 0, 0))
			table(g.look(kinds), curveOver, kinds)
			table(g.look(facts), factOver, facts)
			return
		}
		one := g.column()
		threeColumns(sky, func() { table(one.look(kinds), 0, kinds) }, func() { table(one.look(facts), 0, facts) })
	})
}

// tokensSky is the tokens of each request of the series, split as parts says.
func tokensSky(series *costSeries, parts func(t tokenCounts) []squarePart) skyline {
	return skyline{
		name: "Tokens of each request", requests: len(series.requests),
		parts: func(i int) []squarePart { return parts(series.requests[i].tokens) },
		tip: func(i int) tipWords {
			tokens := series.requests[i].tokens
			out := tipWords{lead: requestLead(i), values: []tipValue{{tokensTitle, fineThousands(tokens.all())}}}
			for _, kind := range series.tokens.held() {
				out.values = append(out.values, tipValue{series.tokens.name(kind), fineThousands(int(tokens[kind]))})
			}
			return out
		},
	}
}

// requestFacts are how many requests took the tokens, and the most that one took.
func (s *costSeries) requestFacts() []tableRow {
	largest := 0
	for _, r := range s.requests {
		largest = max(largest, r.tokens.all())
	}
	return []tableRow{{name: "Requests", value: grouped(len(s.requests))}, {name: "Largest request", value: thousands(largest)}}
}

// tokenRows are the lines of the kinds of token, each with its share of them all.
func tokenRows(tokens tokenCounts) []tableRow {
	var out []tableRow
	for _, kind := range tokens.held() {
		share := float64(tokens[kind]) / float64(max(tokens.all(), 1))
		out = append(out, tableRow{mark: swatch(tokenSigns[kind].ink), name: tokens.name(kind), share: shareText(share), value: thousands(int(tokens[kind]))})
	}
	return out
}

// all is the tokens sent and those that came back.
func (c tokenCounts) all() int { return int(c.input() + c[tokenOutput]) }

// held are the kinds to tell apart: a kind of cached input only when a provider
// reported some of it.
func (c tokenCounts) held() []tokenKind {
	var out []tokenKind
	for kind := range tokenKinds {
		if c[kind] > 0 || kind == tokenFresh || kind == tokenOutput {
			out = append(out, kind)
		}
	}
	return out
}

// name is what a kind is called among these: input alone where none of it was
// cached.
func (c tokenCounts) name(kind tokenKind) string {
	if kind == tokenFresh && !c.cached() {
		return "Input"
	}
	return tokenSigns[kind].name
}

// parts are the kinds as squares, in their order.
func (c tokenCounts) parts(kinds []tokenKind) []squarePart {
	out := make([]squarePart, len(kinds))
	for i, kind := range kinds {
		out[i] = squarePart{float64(c[kind]), tokenSigns[kind].ink}
	}
	return out
}

// tokensBody is the height of what a medium or large card of the tokens of the
// given width shows under its title.
func tokensBody(c CardPref, wide float32, series *costSeries) float32 {
	kinds := len(series.tokens.held())
	if c.Size == cardMedium {
		return besideHundredTall(kinds)
	}
	g := gridOf(inside(wide))
	if g.columns > 1 {
		return curveSide + max(skySquares.tall(), float32(kinds)*g.tall)
	}
	return curveOver + skySquares.tall() + g.height(kinds, curveOver) + g.height(tokenFacts, factOver)
}
