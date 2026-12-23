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

// cacheFactMarks are the icons of what the large card says of the misses and
// the saving, in the order it lists them.
var cacheFactMarks = [factRows]*ui.SVG{
	icon(`<path d="M2.5 12.5h11M4 9.5V7M8 9.5V3.5M12 9.5V5.5"/>`),
	icon(`<circle cx="8" cy="8" r="5.6"/><path d="M4.2 11.8 11.8 4.2"/>`),
	cardIcon(cardCost),
}

// cacheCard is the card of the prompt cache: the share of the input it read, and
// how long it still lasts. From the medium size on it says how the input split,
// and in the large one the curves of the last Turns and the misses. A click
// opens the Cache view.
func (v *cardsView) cacheCard(card CardPref) cardFace {
	return cardFace{
		title: cacheTitle,
		body: func() {
			ui.Show(func() bool { return v.a.panes.shown() == paneBody }, v.a.usage.followCountdown)
			v.cacheFace(card)
		},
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
		ui.DynamicOn(v.a.usage.rate.Get, func(rate float64) { v.a.cardFigure(cacheTitle, shareText(rate), "", v.a.look.text) })
		ui.Row().Style(s.Height(cardHead), s.NoShrink(true)).Children(func() { v.endsFigure(endsSmall) })
	}
}

// rateFigure builds the share of the input the cache read.
func (v *cardsView) rateFigure() ui.Element {
	return v.a.figuresOf(func() string { return shareText(v.a.usage.rate.Get()) }, v.a.look.text)
}

// endsFigure builds how long the cache still lasts, as a clock and the time in
// the secondary color, or the warning color while the end is near, or that a
// compaction ended it, after the mark of a compaction. It builds nothing while
// the time is not known.
func (v *cardsView) endsFigure(size float32) {
	ui.DynamicOn(v.a.usage.ends.Get, func(e cacheEnd) {
		if !e.Known {
			return
		}
		ink := v.a.look.text2
		if e.Near {
			ink = v.a.look.warn
		}
		ui.Row().Style(s.Gap(endsGap), s.NoShrink(true)).Children(func() {
			v.a.mark(endsMark(e), ink, size)
			v.a.figures(e.Text, ink)
		})
	})
}

// endsMark is the mark before the end of the cache: a clock for a time, and
// the mark of a compaction for the end one made.
func endsMark(e cacheEnd) *ui.SVG {
	if e.Text == endsCompacted {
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
	ui.DynamicOn(v.a.usage.kinds.Get, func(kinds [3]cacheKind) {
		rows := make([]tableRow, len(kinds))
		for i, k := range kinds {
			rows[i] = tableRow{mark: v.a.swatch(cacheInks[i]), name: k.Name, share: shareText(k.Share), value: thousands(int(k.Tokens))}
		}
		v.a.table(g.look(rows), over, rows)
	})
}

// cacheFacts builds what the cache did besides the kinds, one to a line: the
// Turns that missed, why the last one did, and what the cache saved. A reason
// that is not known and a cost that is not known are left out.
func (v *cardsView) cacheFacts(g grid, over float32) {
	ui.DynamicOn(v.a.usage.facts.Get, func(f cacheFact) {
		rows := []tableRow{
			{mark: v.a.glyph(cacheFactMarks[0]), name: "Misses", value: strconv.Itoa(f.Misses)},
		}
		if f.Why != "" {
			rows = append(rows, tableRow{mark: v.a.glyph(cacheFactMarks[1]), name: "Last miss", value: f.Why})
		}
		if f.Saved != "" {
			rows = append(rows, tableRow{mark: v.a.glyph(cacheFactMarks[2]), name: "Saved", value: f.Saved})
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
	sum := v.a.usage.cache.Get()
	if sum == nil {
		return 0
	}
	if c.Size == cardMedium {
		return filesOver + float32(len(sum.Kinds))*kindRow
	}
	g := gridOf(inside(wide))
	if g.columns > 1 {
		return curveSide + factRows*g.tall
	}
	facts := 1
	if sum.Why != "" {
		facts++
	}
	if sum.Saved != "" {
		facts++
	}
	return curveOver + curveTall + g.height(len(sum.Kinds), curveOver) + g.height(facts, factOver)
}

// cacheWidth is the width of what the small card over the composer says.
func (v *cardsView) cacheWidth() float32 {
	sum := v.a.usage.cache.Get()
	if sum == nil {
		return 0
	}
	wide := textWidth(cacheTitle, sizeCaption) + gapLoose + textWidth(shareText(sum.Rate), sizeCaption)
	if sum.Ends.Known {
		wide += gapLoose + endsIcon + endsGap + textWidth(sum.Ends.Text, sizeCaption)
	}
	return wide
}
