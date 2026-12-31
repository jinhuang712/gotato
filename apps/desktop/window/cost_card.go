package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// costTitle names the card of the cost.
const costTitle = "Cost"

// mediumGrid is how the medium card sets its table: a line to a kind.
var mediumGrid = grid{1, sizeCaption, kindRow}

// iconCost is the icon of the cost.
var iconCost = icon(`<circle cx="8" cy="8" r="5.6"/><path d="M9.8 6.3C9.5 5.6 8.8 5.3 8 5.3c-1 0-1.8.5-1.8 1.3 0 1.9 3.7.9 3.7 2.8 0 .8-.8 1.3-1.9 1.3-.9 0-1.6-.4-1.9-1.1M8 4.2v1.1M8 10.7v1.1"/>`)

// costCard is the card of what the conversation cost: the total small, over what
// the last requests cost, the three kinds of token from the medium size on, and
// in the large one the sources of the cost too. A click opens the cost summary.
func costCard() cardKind {
	return cardKind{
		name: cardCost, title: costTitle, icon: iconCost, place: placeSidebar, size: cardSmall,
		speaks: func(a *App) bool { return a.usage.costFigures.Get().known },
		body: func(a *App, _ *conversation, card CardPref) {
			ui.DynamicOn(a.usage.cost.Get, func(series *costSeries) { a.cards.costFace(card, series) })
		},
		tall: func(a *App, card CardPref, wide float32) float32 { return a.cards.costBody(card, wide) },
		line: func(a *App) float32 { return a.cards.costWidth() },
		page: cardPage{reports: true, view: func(a *App, cv *conversation, _ string) chartView {
			return newCostView(a.daemon, a.now, &a.usage, cv)
		}},
	}
}

// costFace builds what the card of the cost shows at its size.
func (v *cardsView) costFace(card CardPref, series *costSeries) {
	c := series.figures()
	if !c.known {
		return
	}
	total := money(c.total)
	switch {
	case card.Size == cardMedium:
		kinds, _ := costRows(c)
		headLine(costTitle, totalFigure(total))
		besideHundred(groupParts(c.groups), func() { table(mediumGrid.look(kinds), 0, kinds) })
	case card.Size == cardLarge:
		headLine(costTitle, totalFigure(total))
		v.costWhole(series, c)
	case card.Place == placeComposer:
		lineFaceWith(costTitle, func() { figures(total, colors.text) })
	default:
		cardFigure(costTitle, total, "", colors.text)
		cardFoot(func() {
			costSky(series, func(r costRequest) []squarePart { return []squarePart{{r.cost, colors.running}} }).build(&v.a.room, lowSkySquares)
		})
	}
}

// costWhole builds what each of the last requests cost, and the kinds of token
// and the sources, each with its share and its cost: one under the other, or in
// three columns where the room is wide.
func (v *cardsView) costWhole(series *costSeries, c costFigures) {
	sky := func() ui.Element { return costSky(series, costRequest.groupParts).build(&v.a.room, skySquares) }
	wideBox(v.placeGrid(cardCost), func(g grid) {
		kinds, sources := costRows(c)
		if g.columns == 1 {
			t := g.look(kinds, sources)
			sky().Style(s.Margin(curveOver, 0, 0, 0))
			table(t, curveOver, kinds)
			table(t, tableOver, sources)
			return
		}
		one := g.column()
		threeColumns(sky, func() { table(one.look(kinds), 0, kinds) }, func() { table(one.look(sources), 0, sources) })
	})
}

// costSky is what each request of the series cost, split as parts says.
func costSky(series *costSeries, parts func(r costRequest) []squarePart) skyline {
	return skyline{
		name: "Cost of each request", requests: len(series.requests),
		parts: func(i int) []squarePart { return parts(series.requests[i]) },
		tip: func(i int) tipWords {
			r := series.requests[i]
			out := tipWords{lead: requestLead(i), values: []tipValue{{costTitle, money(r.cost)}}}
			for group, cost := range groupCosts(r.costs) {
				out.values = append(out.values, tipValue{costGroups[group].name, money(cost)})
			}
			return out
		},
	}
}

// requestLead names the request at index i of a conversation, which its pages
// count from 1.
func requestLead(i int) string { return "Request " + grouped(i+1) }

// groupCosts adds the costs of the kinds of token up by the lines of the card.
func groupCosts(costs [tokenKinds]float64) (groups [costGroupCount]float64) {
	for i, group := range costGroups {
		for _, kind := range group.kinds {
			groups[i] += costs[kind]
		}
	}
	return groups
}

// groupParts are the lines of the card as squares, in the order of the lines.
func groupParts(groups [costGroupCount]float64) []squarePart {
	out := make([]squarePart, len(groups))
	for i, cost := range groups {
		out[i] = squarePart{cost, tokenSigns[costGroups[i].kinds[0]].ink}
	}
	return out
}

// groupParts are the costs of a request from the foot of its column up: the
// plain input, which a miss of the cache raises, stands on the baseline.
func (r costRequest) groupParts() []squarePart {
	parts := groupParts(groupCosts(r.costs))
	return append(parts[1:], parts[0])
}

// costRows are the lines of the kinds of token of a cost, and of the sources that
// cost something.
func costRows(c costFigures) (kinds, sources []tableRow) {
	row := func(mark func(), name string, cost float64) tableRow {
		share := 0.0
		if c.total > 0 {
			share = cost / c.total
		}
		return tableRow{mark: mark, name: name, share: shareText(share), value: money(cost)}
	}
	for i, group := range costGroups {
		kinds = append(kinds, row(swatch(tokenSigns[group.kinds[0]].ink), group.name, c.groups[i]))
	}
	for i, source := range sourceSigns {
		if c.sources[i] > 0 {
			sources = append(sources, row(glyph(source.mark), source.name, c.sources[i]))
		}
	}
	return kinds, sources
}

// costBody is the height of what a medium or large card of the cost of the given
// width shows under its title.
func (v *cardsView) costBody(c CardPref, wide float32) float32 {
	if c.Size == cardMedium {
		return besideHundredTall(costGroupCount)
	}
	g := gridOf(inside(wide))
	kinds, sources := costRows(v.a.usage.costFigures.Get())
	if g.columns > 1 {
		return curveSide + float32(max(len(kinds), len(sources)))*g.tall
	}
	return curveOver + skySquares.tall() + g.height(len(kinds), curveOver) + g.height(len(sources), tableOver)
}

// costWidth is the width of what the small card over the composer says.
func (v *cardsView) costWidth() float32 {
	return textWidth(costTitle, sizeCaption) + gapLoose + textWidth(money(v.a.usage.costFigures.Get().total), sizeCaption)
}
