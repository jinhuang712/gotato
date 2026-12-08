package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// costTitle names the card of the cost.
const costTitle = "Cost"

// costInks are the colors of the kinds of token, as the index of look.parts.
var costInks = [costKinds]int{3, 1, 2}

// costSourceMarks are the icons of the sources of a cost.
var costSourceMarks = [costSources]*ui.SVG{
	icon(`<path d="M3 4.8A1.8 1.8 0 0 1 4.8 3h6.4A1.8 1.8 0 0 1 13 4.8v4.4a1.8 1.8 0 0 1-1.8 1.8H7l-2.8 2.3V11A1.6 1.6 0 0 1 3 9.4z"/>`),
	icon(`<rect x="2.5" y="3" width="11" height="10" rx="2"/><circle cx="6" cy="6.4" r="1.1"/><path d="m3 11.6 3.2-3 2.2 2 2-1.8 2.8 2.6"/>`),
	icon(`<path d="M9 2.5H5A1.5 1.5 0 0 0 3.5 4v8A1.5 1.5 0 0 0 5 13.5h6a1.5 1.5 0 0 0 1.5-1.5V6z"/><path d="M9 2.5V6h3.5"/>`),
	icon(`<rect x="2.5" y="3" width="11" height="10" rx="2"/><path d="m5.2 6.2 1.9 1.8-1.9 1.8M8.6 10h2.3"/>`),
	icon(`<circle cx="8" cy="8" r="5.6"/><path d="M2.4 8h11.2M8 2.4c3.2 3.4 3.2 7.8 0 11.2M8 2.4c-3.2 3.4-3.2 7.8 0 11.2"/>`),
	icon(`<path d="M8 2v4M5.8 4.2 8 6.2l2.2-2M8 14v-4M5.8 11.8 8 9.8l2.2 2M3 8h10"/>`),
}

// mediumGrid is how the medium card sets its table: a line to a kind.
var mediumGrid = grid{1, sizeCaption, kindRow, filesOver}

// costCard is the card of what the conversation cost: the total small, the
// three kinds of token from the medium size on, and in the large one the
// sources of the cost too. A click opens the large card and the way to the
// Context.
func (a *App) costCard(card CardPref) cardFace {
	return cardFace{
		label: "Cost card",
		body:  func() { ui.DynamicOn(a.usage.cost.Get, func(c *costSummary) { a.costFace(card, c) }) },
		details: func(open *ui.Signal[bool]) {
			ui.Column().Style(s.Padding(menuPad/2, menuPad, menuPad, menuPad)).Children(func() {
				ui.DynamicOn(a.usage.cost.Get, func(c *costSummary) { a.costWhole(c, gridOf(0)) })
			})
			a.contextLink(open)
		},
	}
}

// costFace builds what the card of the cost shows at its size.
func (a *App) costFace(card CardPref, c *costSummary) {
	if c == nil {
		return
	}
	total := money(c.Total)
	switch {
	case card.Size == cardMedium:
		kinds, _ := a.costRows(c)
		a.headLine(costTitle, a.totalFigure(total))
		a.table(mediumGrid.look(kinds), filesOver, kinds)
	case card.Size == cardLarge:
		a.costWhole(c, a.placeGrid(cardCost))
	case card.Place == placeComposer:
		a.oneLine(costTitle, func() { a.figures(total, a.look.text) })
	default:
		a.cardFigure(costTitle, total, "", a.look.text)
	}
}

// totalFigure builds the total of a card at the end of its title.
func (a *App) totalFigure(total string) func() {
	return func() { a.figures(total, a.look.text).Style(stressed) }
}

// costWhole builds the large card: the total, the bar of the three kinds, and
// under it the kinds and the sources, each with its share and its cost. Where
// the room is wide, the rows stand in three columns, and first says how many
// they stand in before the room is laid out.
func (a *App) costWhole(c *costSummary, first grid) {
	if c == nil {
		return
	}
	a.headLine(costTitle, a.totalFigure(money(c.Total)))
	ui.Row().Style(s.Height(cardBar), s.Gap(partsGap), s.Margin(cardBarOver, 0, 0, 0), s.NoShrink(true)).Children(func() {
		for i, kind := range c.Kinds {
			if kind.Cost > 0 {
				ui.Box().Style(s.Height(s.Fill), s.Grow(float32(kind.Cost)), s.Basis(0), s.Radius(partsRound), s.Background(a.look.parts[costInks[i]]))
			}
		}
	})
	a.wideBox(first, func(g grid) {
		kinds, sources := a.costRows(c)
		t := g.look(kinds, sources)
		a.table(t, g.firstOver, kinds)
		a.table(t, tableOver, sources)
	})
}

// costRows are the lines of the kinds of token of a cost, and of its sources.
func (a *App) costRows(c *costSummary) (kinds, sources []tableRow) {
	row := func(mark func(), part costShare) tableRow {
		share := 0.0
		if c.Total > 0 {
			share = part.Cost / c.Total
		}
		return tableRow{mark: mark, name: part.Name, share: shareText(share), value: money(part.Cost)}
	}
	for i, part := range c.Kinds {
		kinds = append(kinds, row(a.swatch(costInks[i]), part))
	}
	for _, part := range c.Sources {
		sources = append(sources, row(a.glyph(costSourceMarks[slices.Index(costSourceNames[:], part.Name)]), part))
	}
	return kinds, sources
}

// costBody is the height of what a medium or large card of the cost of the given
// width shows under its title.
func (a *App) costBody(c CardPref, wide float32) float32 {
	sum := a.usage.cost.Get()
	if sum == nil {
		return 0
	}
	if c.Size == cardMedium {
		return filesOver + costKinds*kindRow
	}
	g := gridOf(inside(wide))
	return cardBarOver + cardBar + g.height(costKinds, g.firstOver) + g.height(len(sum.Sources), tableOver)
}

// costWidth is the width of what the small card over the composer says.
func (a *App) costWidth() float32 {
	sum := a.usage.cost.Get()
	if sum == nil {
		return 0
	}
	return textWidth(costTitle, sizeCaption) + gapLoose + textWidth(money(sum.Total), sizeCaption)
}
