package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// costTitle names the card of the cost.
const costTitle = "Cost"

// mediumGrid is how the medium card sets its table: a line to a kind.
var mediumGrid = grid{1, sizeCaption, kindRow, listOver}

// costIcon is the icon of the cost.
var costIcon = icon(`<circle cx="8" cy="8" r="5.6"/><path d="M9.8 6.3C9.5 5.6 8.8 5.3 8 5.3c-1 0-1.8.5-1.8 1.3 0 1.9 3.7.9 3.7 2.8 0 .8-.8 1.3-1.9 1.3-.9 0-1.6-.4-1.9-1.1M8 4.2v1.1M8 10.7v1.1"/>`)

// costCard is the card of what the conversation cost: the total small, the
// three kinds of token from the medium size on, and in the large one the
// sources of the cost too. A click opens the cost summary.
func costCard() cardKind {
	return cardKind{
		name: cardCost, title: costTitle, icon: costIcon, place: placeSidebar, size: cardSmall,
		speaks: func(a *App) bool { return a.usage.costFigures.Get().known },
		body: func(a *App, _ *conversation, card CardPref) {
			ui.DynamicOn(a.usage.costFigures.Get, func(c costFigures) { a.cards.costFace(card, c) })
		},
		tall: func(a *App, card CardPref, wide float32) float32 { return a.cards.costBody(card, wide) },
		line: func(a *App) float32 { return a.cards.costWidth() },
		page: cardPage{reports: true, view: func(a *App, cv *conversation, _ string) chartView {
			return newCostView(a.kit, a.daemon, a.now, &a.usage, cv)
		}},
	}
}

// costFace builds what the card of the cost shows at its size.
func (v *cardsView) costFace(card CardPref, c costFigures) {
	if !c.known {
		return
	}
	total := money(c.total)
	switch {
	case card.Size == cardMedium:
		kinds, _ := v.costRows(c)
		v.a.headLine(costTitle, v.a.totalFigure(total))
		v.a.table(mediumGrid.look(kinds), listOver, kinds)
	case card.Size == cardLarge:
		v.a.headLine(costTitle, v.a.totalFigure(total))
		v.costWhole(c, v.placeGrid(cardCost))
	case card.Place == placeComposer:
		v.a.oneLine(costTitle, func() { v.a.figures(total, v.a.look.text) })
	default:
		v.a.cardFigure(costTitle, total, "", v.a.look.text)
	}
}

// costWhole builds the bar of the three kinds of token and,
// under it, the kinds and the sources, each with its share and its cost. Where
// the room is wide, the rows stand in three columns.
func (v *cardsView) costWhole(c costFigures, layout gridLayout) {
	ui.Row().Style(s.Height(cardBar), s.Gap(partsGap), s.Margin(cardBarOver, 0, 0, 0), s.NoShrink(true)).Children(func() {
		for i, cost := range c.groups {
			if cost > 0 {
				ui.Box().Style(s.Height(s.Fill), s.Grow(float32(cost)), s.Basis(0), s.Radius(partsRound), s.Background(tokenSigns[costGroups[i].kinds[0]].ink))
			}
		}
	})
	v.a.wideBox(layout, func(g grid) {
		kinds, sources := v.costRows(c)
		t := g.look(kinds, sources)
		v.a.table(t, g.firstOver, kinds)
		v.a.table(t, tableOver, sources)
	})
}

// costRows are the lines of the kinds of token of a cost, and of the sources that
// cost something.
func (v *cardsView) costRows(c costFigures) (kinds, sources []tableRow) {
	row := func(mark func(), name string, cost float64) tableRow {
		share := 0.0
		if c.total > 0 {
			share = cost / c.total
		}
		return tableRow{mark: mark, name: name, share: shareText(share), value: money(cost)}
	}
	for i, group := range costGroups {
		kinds = append(kinds, row(v.a.swatch(tokenSigns[group.kinds[0]].ink), group.name, c.groups[i]))
	}
	for i, source := range sourceSigns {
		if c.sources[i] > 0 {
			sources = append(sources, row(v.a.glyph(source.mark), source.name, c.sources[i]))
		}
	}
	return kinds, sources
}

// costBody is the height of what a medium or large card of the cost of the given
// width shows under its title.
func (v *cardsView) costBody(c CardPref, wide float32) float32 {
	if c.Size == cardMedium {
		return listOver + costGroupCount*kindRow
	}
	g := gridOf(inside(wide))
	kinds, sources := v.costRows(v.a.usage.costFigures.Get())
	return cardBarOver + cardBar + g.height(len(kinds), g.firstOver) + g.height(len(sources), tableOver)
}

// costWidth is the width of what the small card over the composer says.
func (v *cardsView) costWidth() float32 {
	return textWidth(costTitle, sizeCaption) + gapLoose + textWidth(money(v.a.usage.costFigures.Get().total), sizeCaption)
}
