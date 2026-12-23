package window

import (
	"cmp"
	"fmt"

	"github.com/egoist/mygo/ui"

	s "github.com/egoist/mygo/style"
)

// costStacked is the width under which the two splits of the total stand under
// each other, and the legend under the name of its chart. Over it the names and
// amounts of all contents stand in one line.
const costStacked = 810

// costNotes say how the view measures.
var costNotes = []string{
	"Every amount counts all requests that reported tokens, those of compactions included, each at the rates of the model it was sent to. " +
		"What sub-agents used stands on a line of its own and is not in the total. A request is named by what triggered it: your message, or the tool call before it.",
	"By content is an estimate. The input of a request is shared out by the estimated size of its parts. " +
		"User input is what you wrote. History is the rest of the conversation: replies, reasoning, tool calls, summaries and notices, and all the input of a request with no recorded sizes. " +
		"The lines under the cumulative total are these contents, and add up to it.",
	"When a chart has more requests than it has room for, those side by side share one bar, which shows the highest of them.",
}

// page builds the whole view.
func (v *costView) page() {
	trendPage("cost", costStacked, v.main, func(ui.Element) {})
}

// empty reports whether no request used tokens.
func (v *costView) empty() bool { return len(v.series.Get().requests) == 0 }

func (v *costView) notesButton() { v.trendNotesButton("cost-info", v.notes) }

func (v *costView) main(layout ui.Reader[trendLayout]) {
	ui.Show(v.notes.Get, func() { v.trendNotes(costNotes) })
	ui.Show(v.empty, func() {
		v.trendNothing(cardIcon(cardCost), "No requests yet", func() string { return "The cost appears after the first reply." }, nil)
	}, func() {
		ui.Show(func() bool { return !v.form.Get().priced }, v.unpriced)
		type split struct {
			trendLayout

			series *costSeries
		}
		ui.DynamicOn(func() split { return split{layout.Get(), v.series.Get()} }, func(at split) { v.breakdown(at.series, at.trendLayout) })
		v.helpersLine()
		v.pinnedCharts(layout)
	})
}

// pinnedCharts builds the charts and the list under them. As the page scrolls
// the bars and the heading of the list stay in view, so that a request shows in
// both.
func (v *costView) pinnedCharts(layout ui.Reader[trendLayout]) {
	var whole, bars ui.Reader[ui.Size]
	kept := func() float32 { return bars.Get().Height }
	charts := ui.Column().Key("charts").Style(s.NoShrink(true), staying, s.Background(v.look.canvas), staysAt(layout, func() float32 { return kept() - whole.Get().Height }))
	whole = charts.Size()
	charts.Children(func() {
		v.charts(layout, func(build func()) {
			part := ui.Column().Style(s.NoShrink(true), s.Gap(trendPlotOver))
			bars = part.Size()
			part.Children(build)
		})
	})
	v.ledger(layout, func() float32 {
		if layout.Get().low {
			return 0
		}
		return kept()
	})
}

// staying makes a part that stays in view as wide as the rows that pass under
// it, whose ground is wider than the column.
var staying = s.Of(s.Margin(0, -gapTight), s.Padding(0, gapTight))

// staysAt holds a part of a page at top while the rest scrolls, unless the pane
// is too low for it.
func staysAt(layout ui.Reader[trendLayout], top func() float32) s.Attr {
	return s.Dynamic(func() s.Attr {
		if layout.Get().low {
			return s.Of()
		}
		return s.Of(s.Position(s.Sticky), s.Top(top()))
	})
}

// unpriced says that the price is not known, and for want of which rates.
func (v *costView) unpriced() {
	v.block().Key("unpriced").Style(s.NoShrink(true), s.Padding(gapLoose+2, trendNotePad), s.Margin(0, 0, contextPad-gapTight, 0)).Children(func() {
		ui.Text(func() string { return v.unpricedText(v.series.Get().unpriced) }).Style(s.FontSize(sizeCaption), s.TextColor(v.look.text2))
	})
}

func (v *costView) unpricedText(models []string) string {
	if len(models) == 0 {
		return ""
	}
	name := cmp.Or(v.usage.catalog.name(models[0]), "a model that was not named")
	if more := len(models) - 1; more > 0 {
		name = fmt.Sprintf("%s and %s", name, plural(more, "other model"))
	}
	return "The price is not known: there are no rates for " + name + ". The view shows tokens instead."
}
