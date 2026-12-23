package window

import (
	"slices"

	"github.com/egoist/mygo/ui"

	s "github.com/egoist/mygo/style"
)

// The sizes of the list of the misses, in points.
const (
	missApart = 15
	missRates = 7
	missAt    = 42
)

var (
	iconInto    = icon(`<path d="M3 8h10M9.8 4.8 13 8l-3.2 3.2"/>`)
	iconUnknown = icon(`<circle cx="8" cy="8" r="5.6"/><path d="M6.4 6.5A1.6 1.6 0 1 1 8 8.3v.7M8 11v.1"/>`)
)

// missMarks are the icons of the reasons of a miss.
var missMarks = map[string]*ui.SVG{whyModel: iconModels, whyCompact: iconCompaction, whyIdle: clockIcon, whySetup: iconSettings, "": iconUnknown}

// missList builds the list of the misses in the range, newest first.
func (v *cacheView) missList(charts ui.Element) {
	v.a.trendList("Cache misses", v.list, func() {
		ui.DynamicOn(v.shown.Get, func(shown *cacheShown) {
			if len(shown.missed) == 0 {
				v.a.label("No misses in this range")
				return
			}
			for _, r := range slices.Backward(shown.missed) {
				v.missRow(r, shown.clock(r, v.a.now.zone())).OnClick(func() {
					v.list.Set(false)
					v.cursor.pin(r.turn.Number)
					charts.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Start})
				})
			}
		})
	})
}

// missRow builds the row of one miss: when it was, its reason, and the hit rate
// before it and at it.
func (v *cacheView) missRow(r cacheReply, clock string) ui.Element {
	a := v.a
	return ui.ButtonBase().Key(r.turn.Number).Label("Miss "+clock).Style(trendRow, s.Gap(missApart)).Children(func() {
		a.figures(clock, a.look.text2)
		ui.Row().Style(s.Gap(gapTight), s.Grow(1), s.MinWidth(0)).Children(func() {
			a.mark(missMarks[r.why], a.look.text2, trendFigureIcon)
			a.figures(missText(r), a.look.text)
		})
		ui.Row().Style(s.Gap(missRates), s.NoShrink(true)).Children(func() {
			a.figures(rateText(r.before), a.look.text2)
			a.mark(iconInto, a.look.muted, trendFigureIcon)
			a.figures(rateText(r.rate()), a.look.text).Style(s.FontWeight(weightMedium), s.MinWidth(missAt), s.TextAlign(s.End))
		})
	})
}
