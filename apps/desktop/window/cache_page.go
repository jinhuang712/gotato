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
	v.a.followCountdown()
	trendPage("cache", cacheStacked, v.main, func(charts ui.Element) {
		ui.Show(func() bool { return v.list.Get() && !v.empty() }, func() { v.missList(charts) })
	})
}

// empty reports whether no reply used the cache.
func (v *cacheView) empty() bool { return !v.series.Get().used }

func (v *cacheView) main(layout ui.Reader[trendLayout]) {
	ui.Show(v.notes.Get, func() { v.a.trendNotes(cacheNotes) })
	ui.Show(v.empty, func() {
		v.a.trendNothing(cardIcon(cardCache), "No cache use yet", func() string {
			return "No reply in this conversation reported reading from the cache or writing to it."
		}, nil)
	}, func() {
		v.ending()
		v.charts(layout)
		ui.DynamicOn(func() cacheFigures { return cacheFigures{layout.Get(), v.series.Get().writes} }, v.figures)
	})
}

func (v *cacheView) notesButton() { v.a.trendNotesButton("cache-info", v.notes) }

// controls builds the button that shows the rings on the misses, and the one of
// the range. A narrow view sets them apart.
func (v *cacheView) controls(l trendLayout) {
	v.ringToggle()
	if l.stacked {
		ui.Spacer()
	}
	name := func() string { return rangeText(v.last.Get(), len(v.series.Get().replies)) }
	button := v.a.buttonMenu(v.menu, ui.Placement{Align: s.End, Offset: menuPlaceGap}, func(m *letterMenu) {
		for _, r := range cacheRanges {
			m.Item(rangeText(r.last, len(v.series.Peek().replies)), r.key).Radio(v.last.Peek() == r.last).OnClick(func() { v.last.Set(r.last) })
		}
	})
	v.a.trendChoice(button.Key("cache-range").Label(func() string { return "Range: " + name() }), name, v.menu)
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
	a := v.a
	ui.ToggleBase(v.rings).Key("cache-rings").Label("Mark misses").
		Style(s.Height(controlHeight), s.Padding(0, gapTight), s.Radius(radiusPick), s.Gap(gapTight), s.NoShrink(true), ground, trendOff(v.rings)).
		Children(func() {
			ui.Box().Style(s.Width(ringMark), s.Height(ringMark), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
				a.paintRing(p, r.X+r.W/2, r.Y+r.H/2, (ringMark-ringLine)/2)
			})
			a.figuresOf(func() string { return plural(len(v.shown.Get().missed), "miss") }, a.look.text2)
		})
}

// cacheFigures is what the figures under the charts are arranged by.
type cacheFigures struct {
	trendLayout
	writes bool
}

func (v *cacheView) figures(f cacheFigures) {
	a := v.a
	unit := func() string { return "" }
	count := func(of func(*cacheShown) int) func() string {
		return func() string { return grouped(of(v.shown.Get())) }
	}
	trendFigures(f.trendLayout, func(each s.Attr) {
		a.trendFigure(func() { a.trendFigureName(menuLayers, "Total input") }, count(func(c *cacheShown) int { return int(c.input) }), unit).Style(each)
		for _, kind := range v.series.Peek().kinds() {
			a.trendFigure(func() {
				ui.Row().Style(s.Gap(gapTight)).Children(func() {
					trendDot(a.kindInk(kind))
					a.figures(kindNames[kind], a.look.text2)
				})
			}, count(func(c *cacheShown) int { return int(c.split[kind].Tokens) }), unit).Style(each)
		}
		a.trendFigure(func() { a.trendFigureButton(iconMiss, "Cache misses", v.list) }, count(func(c *cacheShown) int { return len(c.missed) }), unit).Style(each)
	})
}

// ending builds the first line, which says when the cache ends and what it saved
// on the requests of the range, each while it is known.
func (v *cacheView) ending() {
	a := v.a
	saved := ui.NewMemo(func() string { return a.savedText(v.shown.Get().requests) })
	ui.Show(func() bool { return a.usage.ends.Get().Known || saved.Get() != "" }, func() {
		ui.Row().Key("ending").Style(s.Wrap(true), s.Gap(cacheEndApart), s.GapY(gapTight), s.NoShrink(true), s.Margin(0, 0, cacheEndUnder, 0)).Children(func() {
			ui.DynamicOn(a.usage.ends.Get, a.endsLine)
			ui.DynamicOn(saved.Get, a.savedLine)
		})
	})
}

// endsLine says in words when the cache ends, in the warning color while the end
// is near.
func (a *App) endsLine(e cacheEnd) {
	if !e.Known {
		return
	}
	ink, strong := a.look.text2, a.look.text
	if e.Near {
		ink, strong = a.look.warn, a.look.warn
	}
	switch {
	case e.Text == endsCompacted:
		a.factWords(endsMark(e), "Cache ended by a compaction", "", ink, strong)
	case e.Next == 0:
		a.factWords(endsMark(e), "Cache expired", "", ink, strong)
	default:
		a.factWords(endsMark(e), "Cache expires in", e.Text, ink, strong)
	}
}

func (a *App) savedLine(saved string) {
	switch saved {
	case "":
	case savedNothing:
		a.factWords(cardIcon(cardCost), "Nothing saved yet", "", a.look.text2, a.look.text)
	default:
		a.factWords(cardIcon(cardCost), "Saved", saved, a.look.text2, a.look.text)
	}
}

// factWords builds one fact of a quiet line: its icon, its words, and its value
// in the color strong.
func (a *App) factWords(mark *ui.SVG, words, value string, ink, strong s.Color) {
	ui.Row().Style(s.Gap(gapTight), s.NoShrink(true)).Children(func() {
		a.mark(mark, ink, trendFigureIcon)
		a.figures(words, ink)
		if value != "" {
			a.figures(value, strong).Style(s.FontWeight(weightMedium))
		}
	})
}
