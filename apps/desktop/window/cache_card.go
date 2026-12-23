package window

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// cacheTitle names the card of the cache.
const cacheTitle = "Cache"

// The measures of the card of the cache, in points.
const (
	// endsGap is the room between the clock and the time the cache still lasts,
	// and endsIcon and endsSmall the size of the clock beside a rate and under
	// the figure of a small card.
	endsGap   = 4
	endsIcon  = 13
	endsSmall = 12
	// curveTall is the height of the curves in the sidebar, curveOver the room
	// over them, and curveSide the room over the three columns of a card over
	// the composer, where the curves are 8 points lower than their rows.
	curveTall = 56
	curveOver = 12
	curveSide = 8
	// factOver is the room over the facts under the kinds, in the sidebar.
	factOver = 8
	// factRows is how many lines the three columns of the large card stand in.
	factRows = 3
)

// clockIcon is the icon of the time the cache still lasts.
var clockIcon = icon(`<circle cx="8" cy="8" r="5.6"/><path d="M8 5v3.2l2.1 1.3"/>`)

// The icons of what the large card says of the misses.
var (
	iconMisses   = icon(`<path d="M2.5 12.5h11M4 9.5V7M8 9.5V3.5M12 9.5V5.5"/>`)
	iconLastMiss = icon(`<circle cx="8" cy="8" r="5.6"/><path d="M4.2 11.8 11.8 4.2"/>`)
)

// cacheIcon is the icon of the prompt cache.
var cacheIcon = icon(`<ellipse cx="8" cy="4.5" rx="5.2" ry="2.2"/><path d="M2.8 4.5v7c0 3 10.4 3 10.4 0v-7M2.8 8c0 3 10.4 3 10.4 0"/>`)

// cacheCard is the card of the prompt cache: the share of the input it read, and
// how long it still lasts. From the medium size on it says how the input split,
// and in the large one the curves of the last Turns and the misses. A click
// opens the Cache view.
func cacheCard() cardKind {
	return cardKind{
		name: cardCache, title: cacheTitle, icon: cacheIcon, place: placeSidebar, size: cardSmall,
		speaks: func(a *App) bool { return a.usage.cache.Get().used },
		body: func(a *App, _ *conversation, card CardPref) {
			ui.Show(func() bool { return a.panes.shown() == paneBody }, a.usage.followCountdown)
			a.cards.cacheFace(card)
		},
		tall: func(a *App, card CardPref, wide float32) float32 { return a.cards.cacheBody(card, wide) },
		line: func(a *App) float32 { return a.cards.cacheWidth() },
		page: cardPage{reports: true, view: func(a *App, _ *conversation, _ string) chartView {
			return newCacheView(a.kit, a.now, a.popups, &a.usage)
		}},
	}
}

// cacheFace builds what the card of the cache shows at its size.
func (v *cardsView) cacheFace(card CardPref) {
	switch {
	case card.Size == cardMedium:
		v.cacheHead(endsIcon)
		v.cacheKinds(mediumGrid, filesOver)
	case card.Size == cardLarge:
		v.cacheHead(endsIcon)
		v.cacheWhole(v.placeGrid(cardCache))
	case card.Place == placeComposer:
		v.a.oneLine(cacheTitle, func() {
			v.rateFigure()
			v.endsFigure(endsIcon)
		})
	default:
		ui.DynamicOn(v.hitRate, func(rate string) { v.a.cardFigure(cacheTitle, rate, "", v.a.look.text) })
		ui.Row().Style(s.Height(cardHead), s.NoShrink(true)).Children(func() { v.endsFigure(endsSmall) })
	}
}

// hitRate is the share of the input the cache read.
func (v *cardsView) hitRate() string { return shareText(v.a.usage.tokens.Get().share(tokenHit)) }

func (v *cardsView) rateFigure() ui.Element { return v.a.figuresOf(v.hitRate, v.a.look.text) }

// endsFigure builds how long the cache still lasts, as a clock and the time in
// the secondary color, or the warning color while the end is near, or that a
// compaction ended it, after the mark of a compaction. It builds nothing while
// the time is not known.
func (v *cardsView) endsFigure(size float32) {
	ui.DynamicOn(v.a.usage.ends.Get, func(e cacheEnd) {
		if e.state == cacheNotKnown {
			return
		}
		ink := v.a.look.text2
		if e.near() {
			ink = v.a.look.warn
		}
		ui.Row().Style(s.Gap(endsGap), s.NoShrink(true)).Children(func() {
			v.a.mark(endsMark(e), ink, size)
			v.a.figures(e.words(), ink)
		})
	})
}

// endsMark is the mark before the end of the cache: a clock for a time, and
// the mark of a compaction for the end one made.
func endsMark(e cacheEnd) *ui.SVG {
	if e.state == cacheCompacted {
		return iconCompaction
	}
	return clockIcon
}

// cacheHead builds the first line of a card of the cache: its title, and at its
// end the time the cache lasts and the rate.
func (v *cardsView) cacheHead(size float32) {
	v.a.headLine(cacheTitle, func() {
		v.endsFigure(size)
		v.rateFigure().Style(stressed)
	})
}

// cacheKinds builds the three kinds of the input, one to a line with their share
// and their tokens, over room as high as over.
func (v *cardsView) cacheKinds(g grid, over float32) {
	ui.DynamicOn(v.a.usage.tokens.Get, func(tokens tokenCounts) {
		rows := make([]tableRow, inputKinds)
		for kind := range inputKinds {
			rows[kind] = tableRow{mark: v.a.swatch(tokenInks[kind]), name: tokenNames[kind], share: shareText(tokens.share(kind)), value: thousands(int(tokens[kind]))}
		}
		v.a.table(g.look(rows), over, rows)
	})
}

// cacheFacts builds what the cache did besides the kinds, one to a line: the
// Turns that missed, why the last one did, and what the cache saved. A reason
// that is not known and a cost that is not known are left out.
func (v *cardsView) cacheFacts(g grid, over float32) {
	ui.DynamicOn(v.a.usage.facts.Get, func(f cacheFacts) {
		rows := []tableRow{
			{mark: v.a.glyph(iconMisses), name: "Misses", value: strconv.Itoa(f.misses)},
		}
		if f.why != whyUnknown {
			rows = append(rows, tableRow{mark: v.a.glyph(iconLastMiss), name: "Last miss", value: missWords[f.why]})
		}
		if f.saved.known {
			rows = append(rows, tableRow{mark: v.a.glyph(costIcon), name: "Saved", value: f.saved.words()})
		}
		v.a.table(g.look(rows), over, rows)
	})
}

// cacheWhole builds the curves beneath the heading, along with the
// three kinds and the facts, one under the other, or in three columns where the
// room is wide.
func (v *cardsView) cacheWhole(layout gridLayout) {
	v.a.wideBox(layout, func(g grid) {
		if g.columns == 1 {
			v.curveChart(g.chartHeight()).Style(s.Margin(curveOver, 0, 0, 0))
			v.cacheKinds(g, curveOver)
			v.cacheFacts(g, factOver)
			return
		}
		ui.Row().Style(s.Margin(curveSide, 0, 0, 0), s.Gap(fileApart), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			v.curveChart(factRows*g.tall-curveSide).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() { v.cacheKinds(g.column(), 0) })
			// The facts start level with the kinds, and not in the middle, for
			// they are fewer lines while a reason or a cost is left out.
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.AlignSelf(s.Start)).Children(func() { v.cacheFacts(g.column(), 0) })
		})
	})
}

// cacheBody is the height of what a medium or large card of the cache of the
// given width shows under its title.
func (v *cardsView) cacheBody(c CardPref, wide float32) float32 {
	if c.Size == cardMedium {
		return filesOver + float32(inputKinds)*kindRow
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
