package window

import (
	"time"

	"github.com/egoist/mygo/ui"

	s "github.com/egoist/mygo/style"
)

// The sizes of the page of the Speed view, in points. speedStacked is the width
// under which the reference lines of a chart go under its name.
const (
	speedStacked = 500
	speedAxisWay = 74
)

var (
	iconPeak   = icon(`<path d="M1.5 12.5 6 4.5l2.7 4.6L10.7 6l3.8 6.5z"/>`)
	iconOutput = icon(`<path d="M2.5 4.5h11M2.5 8h7M2.5 11.5h9"/>`)
)

// speedNotes say how the view measures.
var speedNotes = []string{
	"By reply gives each reply equal space. By time shows the actual length of the pauses. A compaction gap spans the time between replies when compaction took place.",
	"Output speed averages the total output over generation time. First token uses the arithmetic mean. Each median gives replies equal weight. The selected window includes replies that started within it.",
}

// zone is the time zone the window writes clock times in.
func (a *App) zone() *time.Location { return a.cfg.Now().Location() }

func (v *speedView) page() {
	trendPage("speed", speedStacked, v.main, func(charts ui.Element) {
		ui.Show(v.listed, func() { v.gapList(charts) })
	})
}

func (v *speedView) main(layout ui.Reader[trendLayout]) {
	v.controls(layout)
	ui.Show(v.period.Get, v.periodPanel)
	ui.Show(v.notes.Get, v.notesPanel)
	ui.Show(v.empty, v.emptyRange, func() {
		v.charts(layout)
		ui.DynamicOn(layout.Get, v.figures)
	})
}

// controls builds the axis on the left, the selected gap beside it, and the
// time window on the right.
func (v *speedView) controls(layout ui.Reader[trendLayout]) {
	timed := func() bool { return v.series.Get().timed }
	ui.Row().Key("controls").Style(s.NoShrink(true), s.Gap(trendRowGap), s.Margin(0, 0, contextGap-gapLoose, 0)).Children(func() {
		seg := ui.SegmentedBase(v.axis)
		seg.Group.Label("Horizontal axis").KeepFocus().Style(s.Width(2*speedAxisWay+4), s.NoShrink(true), s.Padding(2), s.Radius(radiusPick+2), s.Background(v.a.look.fill)).Children(func() {
			for i, name := range []string{"By reply", "By time"} {
				way := seg.Segment().Label(name)
				v.a.segment(way, "speed-axis", name, func() bool { return v.axis.Get() == i })
				if i == axisTime {
					way.Disabled(func() bool { return !timed() })
				}
			}
		})
		ui.Show(func() bool { return v.pick.Get().kind == pickGap && !v.period.Get() }, func() {
			ui.DynamicOn(layout.Get, v.gapNote)
		})
		ui.Spacer()
		v.periodButton(timed)
	})
}

// gapNote says how long the gap under the cursor lasts. A narrow view has no
// room beside the controls, and puts it under them.
func (v *speedView) gapNote(l trendLayout) {
	a := v.a
	name := "Compaction gap"
	row := ui.Row().Key("gap-note").Style(s.Gap(gapTight), s.NoShrink(true))
	if l.stacked {
		row.Style(s.Position(s.Absolute), s.Top(segmentHeight+gapLoose+gapTight), s.Left(0))
	}
	row.Children(func() {
		a.mark(iconCompaction, a.look.text2, trendFigureIcon)
		a.figuresOf(func() string {
			if at := v.pick.Get(); at.kind == pickGap && v.shown.Get().timed {
				return name + " · " + v.gapLength(at.index)
			}
			return name
		}, a.look.text2)
	})
}

func (v *speedView) notesButton() { v.a.trendNotesButton("speed-info", v.notes) }

func (v *speedView) notesPanel() { v.a.trendNotes(speedNotes) }

// emptyRange stands in place of the charts of a window with no replies.
func (v *speedView) emptyRange() {
	a := v.a
	a.trendNothing(iconCompaction, "No samples in this range", func() string { return v.shown.Get().emptyReason() }, func() {
		a.textButton("speed-full", "Show all replies", nil, nil).Style(s.Background(a.look.fill), s.Margin(gapLoose, 0, 0, 0)).OnClick(func() {
			v.window.Set(speedWindow{})
			v.period.Set(false)
		})
	})
}

// figures builds the figures of the window in one row, or in pairs.
func (v *speedView) figures(l trendLayout) {
	a := v.a
	named := func(mark *ui.SVG, name string) func() { return func() { a.trendFigureName(mark, name) } }
	of := func(text func(*speedShown) string) func() string {
		return func() string { return text(v.shown.Get()) }
	}
	unit := func(text string) func() string { return func() string { return text } }
	trendFigures(l, func(each s.Attr) {
		a.trendFigure(named(iconChat, "Replies"), of(func(w *speedShown) string { return grouped(len(w.replies())) }), unit("")).Style(each)
		a.trendFigure(named(iconPeak, "Peak speed"), of(func(w *speedShown) string { return metricText(speedRate, w.peak) }), unit("tok/s")).Style(each)
		a.trendFigure(named(iconOutput, "Total output"), of(func(w *speedShown) string { return grouped(int(w.output)) }), unit("tokens")).Style(each)
		a.trendFigure(v.gapButton, of(func(w *speedShown) string { return grouped(len(w.pauses())) }), of((*speedShown).pausedText)).Style(each)
	})
}
