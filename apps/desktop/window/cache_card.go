package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// cacheTitle names the card of the cache.
const cacheTitle = "Cache"

// The measures of the card of the cache, in points.
const (
	// endsGap is the room between the clock and the time the cache still lasts,
	// and endsIcon and endsSmall the size of the clock beside a rate and in a
	// small card.
	endsGap   = 4
	endsIcon  = 13
	endsSmall = 12
	// curveTall is the height of a chart in the sidebar, curveOver the room
	// over it, and curveSide the room over the three columns of a card over
	// the composer, where the curves are 8 points lower than their rows.
	curveTall = 56
	curveOver = 12
	curveSide = 8
	// factOver is the room over the facts under the kinds, in the sidebar.
	factOver = 8
	// factRows is how many lines the three columns of the large card stand in.
	factRows = 3
)

// iconClock is the icon of the time the cache still lasts.
var iconClock = icon(`<circle cx="8" cy="8" r="5.6"/><path d="M8 5v3.2l2.1 1.3"/>`)

// The icons of what the large card says of the misses.
var (
	iconMisses   = icon(`<path d="M2.5 12.5h11M4 9.5V7M8 9.5V3.5M12 9.5V5.5"/>`)
	iconLastMiss = icon(`<circle cx="8" cy="8" r="5.6"/><path d="M4.2 11.8 11.8 4.2"/>`)
)

// iconCache is the icon of the prompt cache.
var iconCache = icon(`<ellipse cx="8" cy="4.5" rx="5.2" ry="2.2"/><path d="M2.8 4.5v7c0 3 10.4 3 10.4 0v-7M2.8 8c0 3 10.4 3 10.4 0"/>`)

// cacheCard is the card of the prompt cache: the share of the input it read, and
// how long it still lasts, over how that share went. From the medium size on it says how the input split,
// and in the large one the curves of the last Turns and the misses. Until a
// request uses the cache, all of these are notKnown. A click opens the Cache
// view.
func cacheCard() cardKind {
	return cardKind{
		name: cardCache, title: cacheTitle, icon: iconCache, place: placeSidebar, size: cardSmall,
		body: func(a *App, _ *conversation, card CardPref) {
			ui.Show(a.panes.on(paneBody), a.usage.followCountdown)
			a.cards.cacheFace(card)
		},
		tall: func(a *App, card CardPref, wide float32) float32 { return a.cards.cacheBody(card, wide) },
		line: func(a *App) float32 { return a.cards.cacheWidth() },
		page: cardPage{reports: true, view: func(a *App, _ *conversation, _ string) chartView {
			return newCacheView(a.now, a.popups, &a.usage)
		}},
	}
}

// cacheFace builds what the card of the cache shows at its size.
func (v *cardsView) cacheFace(card CardPref) {
	switch {
	case card.Size == cardMedium:
		v.cacheHead()
		ui.DynamicOn(v.a.usage.tokens.Get, func(tokens tokenCounts) {
			besideHundred(tokens.inputSquares(), func() { cacheKinds(mediumGrid, 0, tokens) })
		})
	case card.Size == cardLarge:
		v.cacheHead()
		v.cacheWhole(v.placeGrid(cardCache))
	case card.Place == placeComposer:
		lineFaceWith(cacheTitle, func() {
			v.rateFigure()
			v.endsFigure(endsIcon, cacheEnd.words)
		})
	default:
		lasts := ui.NewMemo(func() bool { return v.a.usage.ends.Get().state == cacheLasts })
		cardName(cacheTitle, func() {
			ui.Show(lasts.Get, func() { v.endsFigure(endsSmall, cacheEnd.brief) })
		})
		ui.DynamicOn(v.hitRate, func(rate string) { cardNumber(rate, "", colors.text) })
		cardFoot(v.cacheFoot)
	}
}

// cacheFoot builds what stands under the rate of the small card: how the rate went,
// and nothing before a request used the cache. A cache that ended says so there, for
// the words are longer than the title leaves room for and the curve does not go on.
func (v *cardsView) cacheFoot() {
	type foot struct{ used, ended bool }
	ui.DynamicOn(func() foot {
		state := v.a.usage.ends.Get().state
		return foot{v.a.usage.tokens.Get().cached(), state == cacheExpired || state == cacheCompacted}
	}, func(now foot) {
		switch {
		case now.ended:
			v.endsFigure(endsSmall, cacheEnd.words)
		case now.used:
			v.curveChart(cardHead, tokenHit)
		}
	})
}

// inputSquares are the kinds of the input as squares, and none before a request used
// the cache.
func (c tokenCounts) inputSquares() []squarePart {
	if !c.cached() {
		return nil
	}
	out := make([]squarePart, inputKinds)
	for kind := range inputKinds {
		out[kind] = squarePart{float64(c[kind]), tokenSigns[kind].ink}
	}
	return out
}

// hitRate is the share of the input the cache read.
func (v *cardsView) hitRate() string {
	tokens := v.a.usage.tokens.Get()
	if !tokens.cached() {
		return notKnown
	}
	return shareText(tokens.share(tokenHit))
}

func (v *cardsView) rateFigure() ui.Element { return figuresOf(v.hitRate, colors.text) }

// endsFigure builds how long the cache still lasts, as a clock and the time that
// says writes in the secondary color, or the warning color while the end is near,
// or that a compaction ended it, after the mark of a compaction. It builds nothing
// while the time is not known.
func (v *cardsView) endsFigure(size float32, says func(cacheEnd) string) {
	ui.DynamicOn(v.a.usage.ends.Get, func(e cacheEnd) {
		if e.state == cacheNotKnown {
			return
		}
		ink := colors.text2
		if e.near() {
			ink = colors.warn
		}
		ui.Row().Style(s.Gap(endsGap), s.NoShrink(true)).Children(func() {
			iconIn(endsMark(e), ink, size)
			figures(says(e), ink)
		})
	})
}

// endsMark is the mark before the end of the cache: a clock for a time, and
// the mark of a compaction for the end one made.
func endsMark(e cacheEnd) *ui.SVG {
	if e.state == cacheCompacted {
		return iconCompaction
	}
	return iconClock
}

// cacheHead builds the first line of a card of the cache: its title, and at its
// end the time the cache lasts and the rate.
func (v *cardsView) cacheHead() {
	headLine(cacheTitle, func() {
		v.endsFigure(endsIcon, cacheEnd.words)
		v.rateFigure().Style(stressed)
	})
}

// cacheKinds builds the three kinds of the input, one to a line with their share
// and their tokens, over room as high as over.
func cacheKinds(g grid, over float32, tokens tokenCounts) {
	rows := make([]tableRow, inputKinds)
	for kind := range inputKinds {
		rows[kind] = tableRow{mark: swatch(tokenSigns[kind].ink), name: tokenSigns[kind].name, value: notKnown}
		if tokens.cached() {
			rows[kind].share, rows[kind].value = shareText(tokens.share(kind)), thousands(int(tokens[kind]))
		}
	}
	table(g.look(rows), over, rows)
}

// cacheFacts builds what the cache did besides the kinds, one to a line: the
// Turns that missed, why the last one did, and what the cache saved. A reason
// that is not known and a cost that is not known are left out.
func (v *cardsView) cacheFacts(g grid, over float32) {
	ui.DynamicOn(v.a.usage.facts.Get, func(f cacheFacts) {
		misses := notKnown
		if f.used {
			misses = grouped(f.misses)
		}
		rows := []tableRow{{mark: glyph(iconMisses), name: "Misses", value: misses}}
		if f.why != whyUnknown {
			rows = append(rows, tableRow{mark: glyph(iconLastMiss), name: "Last miss", value: missSigns[f.why].name})
		}
		if f.saved.known {
			rows = append(rows, tableRow{mark: glyph(iconCost), name: "Saved", value: f.saved.words()})
		}
		table(g.look(rows), over, rows)
	})
}

// cacheWhole builds the curves beneath the heading, along with the
// three kinds and the facts, one under the other, or in three columns where the
// room is wide.
func (v *cardsView) cacheWhole(layout gridLayout) {
	kinds := func(g grid, over float32) {
		ui.DynamicOn(v.a.usage.tokens.Get, func(tokens tokenCounts) { cacheKinds(g, over, tokens) })
	}
	all := []tokenKind{tokenHit, tokenWrite, tokenFresh}
	wideBox(layout, func(g grid) {
		if g.columns == 1 {
			v.curveChart(g.chartHeight(), all...).Style(s.Margin(curveOver, 0, 0, 0))
			kinds(g, curveOver)
			v.cacheFacts(g, factOver)
			return
		}
		threeColumns(func() ui.Element { return v.curveChart(factRows*g.tall-curveSide, all...) },
			func() { kinds(g.column(), 0) }, func() { v.cacheFacts(g.column(), 0) })
	})
}

// cacheBody is the height of what a medium or large card of the cache of the
// given width shows under its title.
func (v *cardsView) cacheBody(c CardPref, wide float32) float32 {
	if c.Size == cardMedium {
		return besideHundredTall(int(inputKinds))
	}
	g := gridOf(inside(wide))
	if g.columns > 1 {
		return curveSide + factRows*g.tall
	}
	rows, facts := 1, v.a.usage.facts.Get()
	if facts.why != whyUnknown {
		rows++
	}
	if facts.saved.known {
		rows++
	}
	return curveOver + curveTall + g.height(int(inputKinds), curveOver) + g.height(rows, factOver)
}

// cacheWidth is the width of what the small card over the composer says.
func (v *cardsView) cacheWidth() float32 {
	wide := textWidth(cacheTitle, sizeCaption) + gapLoose + textWidth(v.hitRate(), sizeCaption)
	if ends := v.a.usage.ends.Get().words(); ends != "" {
		wide += gapLoose + endsIcon + endsGap + textWidth(ends, sizeCaption)
	}
	return wide
}
