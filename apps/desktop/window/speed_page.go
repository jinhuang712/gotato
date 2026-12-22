package window

import (
	"time"

	"github.com/egoist/mygo/ui"

	s "github.com/egoist/mygo/style"
)

// The sizes of the page of the Speed view, in points.
const (
	// speedStacked is the width under which a chart's reference lines go under
	// its name, and speedPaired the one under which the figures stand in pairs.
	speedStacked = 500
	speedPaired  = 620
	speedAxisWay = 74
	speedRowGap  = 14
	// speedFiguresOver is the room over the figures.
	speedFiguresOver = 25
	speedNotePad     = 15
	// speedEmpty is the least height of a range with no samples.
	speedEmpty     = 260
	speedEmptyIcon = 25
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

// speedLayout is how a narrow view arranges its parts: the reference lines of a
// chart stacked under its name, and the figures in pairs.
type speedLayout struct{ stacked, paired bool }

// zone is the time zone the window writes clock times in.
func (a *App) zone() *time.Location { return a.cfg.Now().Location() }

// page builds the whole view, as high as the pane or higher, which scrolls.
func (v *speedView) page() {
	scroll := ui.ScrollView().Key("speed").Style(s.Grow(1), s.MinHeight(0))
	pane := scroll.Size()
	scroll.Children(func() {
		main := ui.Column().Style(inspectionColumn, s.MaxWidth(contextMaxWidth), s.NoShrink(true), s.Gap(0), s.MinHeight(func() float32 { return pane.Get().Height }))
		size := main.Size()
		layout := ui.NewMemo(func() speedLayout {
			width := size.Get().Width - 2*contextPad
			return speedLayout{stacked: width < speedStacked, paired: width < speedPaired}
		})
		main.Children(func() { v.main(layout) })
		ui.Show(v.listed, func() { v.gapList(main) })
	})
}

func (v *speedView) main(layout ui.Reader[speedLayout]) {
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
func (v *speedView) controls(layout ui.Reader[speedLayout]) {
	timed := func() bool { return v.series.Get().timed }
	ui.Row().Key("controls").Style(s.NoShrink(true), s.Gap(speedRowGap), s.Margin(0, 0, contextGap-gapLoose, 0)).Children(func() {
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
func (v *speedView) gapNote(l speedLayout) {
	a := v.a
	name := "Compaction gap"
	row := ui.Row().Key("gap-note").Style(s.Gap(gapTight), s.NoShrink(true))
	if l.stacked {
		row.Style(s.Position(s.Absolute), s.Top(segmentHeight+gapLoose), s.Left(0))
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

// notesButton builds the button of the header that opens the notes.
func (v *speedView) notesButton() {
	v.a.iconButton("speed-info", iconAbout, "How it’s measured").Expanded(v.notes.Get).OnClick(func() { v.notes.Set(!v.notes.Peek()) })
}

// notesPanel builds the notes on how the view measures.
func (v *speedView) notesPanel() {
	notes := v.a.block().Key("speed-notes").Style(s.NoShrink(true), s.Padding(speedNotePad), s.Gap(gapTight), s.Margin(0, 0, contextPad-gapTight, 0)).Children(func() {
		for _, note := range speedNotes {
			ui.Text(note).Style(s.FontSize(sizeCaption), s.TextColor(v.a.look.text2))
		}
	})
	notes.ScrollIntoView(ui.ScrollIntoViewOptions{})
}

// emptyRange stands in place of the charts of a window with no replies.
func (v *speedView) emptyRange() {
	a := v.a
	ui.Column().Key("speed-empty").Style(s.Grow(1), s.MinHeight(speedEmpty), s.Align(s.Center), s.Justify(s.Center), s.Gap(gapLoose)).Children(func() {
		a.mark(iconCompaction, a.look.text2, speedEmptyIcon)
		contextHeading("No samples in this range")
		ui.Text(func() string { return v.shown.Get().emptyReason() }).Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.TextAlign(s.Center))
		a.textButton("speed-full", "Show full session", nil, nil).Style(s.Background(a.look.fill), s.Margin(gapLoose, 0, 0, 0)).OnClick(func() {
			v.window.Set(speedWindow{})
			v.period.Set(false)
		})
	})
}

// figures builds the figures of the window in one row, or in pairs.
func (v *speedView) figures(l speedLayout) {
	a := v.a
	named := func(mark *ui.SVG, name string) func() { return func() { a.trendFigureName(mark, name) } }
	of := func(text func(*speedShown) string) func() string {
		return func() string { return text(v.shown.Get()) }
	}
	unit := func(text string) func() string { return func() string { return text } }
	row := ui.Row().Key("figures").Style(s.Align(s.Start), s.Justify(s.SpaceBetween), s.NoShrink(true), s.Margin(speedFiguresOver, 0, 0, 0))
	each := s.Of()
	if l.paired {
		row.Style(s.Wrap(true), s.GapY(speedRowGap))
		each = s.Width(s.Percent(100 / 2))
	}
	row.Children(func() {
		a.trendFigure(named(iconChat, "Replies"), of(func(w *speedShown) string { return grouped(len(w.replies())) }), unit("")).Style(each)
		a.trendFigure(named(iconPeak, "Peak speed"), of(func(w *speedShown) string { return metricText(speedRate, w.peak) }), unit("tok/s")).Style(each)
		a.trendFigure(named(iconOutput, "Total output"), of(func(w *speedShown) string { return grouped(int(w.output)) }), unit("tokens")).Style(each)
		a.trendFigure(v.gapButton, of(func(w *speedShown) string { return grouped(len(w.pauses())) }), of((*speedShown).pausedText)).Style(each)
	})
}
