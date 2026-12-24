package window

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	s "github.com/egoist/mygo/style"
)

// The sizes of the page of the Cache view, in points. cacheStacked is the width
// under which the controls and the legend go under the names of the charts.
const (
	cacheStacked  = 690
	cacheEndUnder = 22
	cacheEndApart = 28
)

// cacheRange is a choice of how many of the last replies show, with its key in
// the menu.
type cacheRange struct {
	last int
	key  ui.Key
}

var cacheRanges = []cacheRange{{0, ui.KeyA}, {24, ui.Key2}, {12, ui.Key1}, {5, ui.Key5}}

var iconMiss = icon(`<path d="M2 4h2.6L8 12l3.4-8H14"/>`)

// cacheNotes say how the view measures.
var cacheNotes = []string{
	"Hit rate is the share of input tokens read from the cache. For a range it is all cache hits over all input. The totals include the requests that compactions made, which the charts leave out.",
	"A miss is a reply that read less than half of the tokens it could reuse: those the reply before it left in the cache, as far as its own input goes.",
}

// page builds the whole view.
func (v *cacheView) page() {
	v.usage.followCountdown()
	trendPage("cache", cacheStacked, v.main, func(charts ui.Element) {
		ui.Show(func() bool { return v.list.Get() && !v.empty() }, func() { v.missList(charts) })
	})
}

// empty reports whether no reply used the cache.
func (v *cacheView) empty() bool { return !v.series.Get().used }

func (v *cacheView) main(layout ui.Reader[trendLayout]) {
	ui.Show(v.notes.Get, func() { trendNotes(cacheNotes) })
	ui.Show(v.empty, func() {
		trendNothing(iconCache, "No cache use yet", func() string {
			return "No reply in this conversation reported reading from the cache or writing to it."
		}, nil)
	}, func() {
		v.ending()
		// [IMPORTANT] the charts end the app with no reply to draw, as when a compaction alone used the cache.
		ui.Show(func() bool { return len(v.series.Get().replies) > 0 }, func() { v.charts(layout) })
		ui.DynamicOn(func() cacheFigures { return cacheFigures{layout.Get(), v.series.Get().writes} }, v.totals)
	})
}

func (v *cacheView) notesButton() { trendNotesButton("cache-info", v.notes) }

// controls builds the button that shows the rings on the misses, and the one of
// the range. A narrow view sets them apart.
func (v *cacheView) controls(l trendLayout) {
	v.ringToggle()
	if l.stacked {
		ui.Spacer()
	}
	name := func() string { return rangeText(v.last.Get(), len(v.series.Get().replies)) }
	button := v.popups.buttonMenu(v.menu, ui.Placement{Align: s.End, Offset: menuPlaceGap}, func(m *letterMenu) {
		for _, r := range cacheRanges {
			m.Item(rangeText(r.last, len(v.series.Peek().replies)), r.key).Radio(v.last.Peek() == r.last).OnClick(func() { v.last.Set(r.last) })
		}
	})
	trendChoice(button.Key("cache-range").Label(func() string { return "Range: " + name() }), name, v.menu)
}

// rangeText names a range of the last replies of n, or all of them.
func rangeText(last, n int) string {
	switch {
	case last > 0:
		return fmt.Sprintf("Last %d replies", last)
	case n == 1:
		return "1 reply"
	}
	return fmt.Sprintf("All %s replies", grouped(n))
}

// ringToggle builds the button that counts the misses of the range and shows and
// hides the rings on them.
func (v *cacheView) ringToggle() {
	ui.ToggleBase(v.rings).Key("cache-rings").Label("Mark misses").
		Style(s.Height(controlHeight), s.Padding(0, gapTight), s.Radius(radiusPick), s.Gap(gapTight), s.NoShrink(true), ground, trendOff(v.rings)).
		Children(func() {
			ui.Box().Style(s.Width(ringMark), s.Height(ringMark), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
				paintRing(p, r.X+r.W/2, r.Y+r.H/2, (ringMark-ringLine)/2)
			})
			figuresOf(func() string { return plural(len(v.shown.Get().missed), "miss") }, colors.text2)
		})
}

// cacheFigures is what the figures under the charts are arranged by.
type cacheFigures struct {
	trendLayout

	writes bool
}

func (v *cacheView) totals(f cacheFigures) {
	unit := func() string { return "" }
	count := func(of func(*cacheShown) int) func() string {
		return func() string { return grouped(of(v.shown.Get())) }
	}
	trendFigures(f.trendLayout, func(each s.Attr) {
		trendFigure(func() { trendFigureName(iconLayers, "Total input") }, count(func(c *cacheShown) int { return int(c.tokens.input()) }), unit).Style(each)
		for _, kind := range v.series.Peek().kinds() {
			trendFigure(func() {
				ui.Row().Style(s.Gap(gapTight)).Children(func() {
					trendDot(tokenSigns[kind].ink)
					figures(tokenSigns[kind].name, colors.text2)
				})
			}, count(func(c *cacheShown) int { return int(c.tokens[kind]) }), unit).Style(each)
		}
		trendFigure(func() { trendFigureButton(iconMiss, "Cache misses", v.list) }, count(func(c *cacheShown) int { return len(c.missed) }), unit).Style(each)
	})
}

// ending builds the first line, which says when the cache ends and what it saved
// on the requests of the range, each while it is known.
func (v *cacheView) ending() {
	saved := ui.NewMemo(func() saving { return v.usage.saved(v.shown.Get().requests) })
	ui.Show(func() bool { return v.usage.ends.Get().state != cacheNotKnown || saved.Get().known }, func() {
		ui.Row().Key("ending").Style(s.Wrap(true), s.Gap(cacheEndApart), s.GapY(gapTight), s.NoShrink(true), s.Margin(0, 0, cacheEndUnder, 0)).Children(func() {
			ui.DynamicOn(v.usage.ends.Get, endsLine)
			ui.DynamicOn(saved.Get, savedLine)
		})
	})
}

// endsLine says in words when the cache ends, in the warning color while the end
// is near.
func endsLine(e cacheEnd) {
	ink, strong := colors.text2, colors.text
	if e.near() {
		ink, strong = colors.warn, colors.warn
	}
	switch e.state {
	case cacheCompacted:
		factWords(endsMark(e), "Cache ended by a compaction", "", ink, strong)
	case cacheExpired:
		factWords(endsMark(e), "Cache expired", "", ink, strong)
	case cacheLasts:
		factWords(endsMark(e), "Cache expires in", e.words(), ink, strong)
	case cacheNotKnown:
	}
}

func savedLine(saved saving) {
	switch {
	case !saved.known:
	case saved.amount <= 0:
		factWords(iconCost, "Nothing saved yet", "", colors.text2, colors.text)
	default:
		factWords(iconCost, "Saved", money(saved.amount), colors.text2, colors.text)
	}
}
