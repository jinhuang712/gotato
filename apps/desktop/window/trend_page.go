package window

import (
	"strings"

	"github.com/egoist/mygo/ui"

	s "github.com/egoist/mygo/style"
)

// The sizes of the page of an expanded view with charts, in points.
const (
	// trendPaired is the width under which the figures stand in pairs.
	trendPaired = 620
	trendRowGap = 14
	// trendLow is the height of the pane under which nothing in it stays in view
	// while the rest scrolls.
	trendLow = 480
	// trendFiguresOver is the room over the figures.
	trendFiguresOver = 25
	trendNotePad     = 15
	// trendEmpty is the least height of what stands in place of the charts.
	trendEmpty     = 260
	trendEmptyIcon = 25
	trendHeadTall  = 29
	trendHeadIcon  = 17
	trendReadSize  = 18
	// trendApart is the room over the heading of a chart under another.
	trendApart = 11
	// trendRowTall is the height of a row of the list under the charts.
	trendRowTall = 32
)

// trendLayout is how a narrow view arranges its parts: what stands beside the
// name of a chart stacked under it, and the figures in pairs. low says the pane
// has no height to keep a part in view while the rest scrolls.
type trendLayout struct{ stacked, paired, low bool }

// trendPage builds a view with charts, as high as the pane or higher, which
// scrolls. The headings stack under the width stacked. main builds the charts,
// and under builds what stands below them, given their element.
func trendPage(key string, stacked float32, main func(layout ui.Reader[trendLayout]), under func(charts ui.Element)) {
	scroll := ui.ScrollView().Key(key).Style(s.Grow(1), s.MinHeight(0))
	pane := scroll.Size()
	scroll.Children(func() {
		charts := ui.Column().Style(inspectionColumn, s.MaxWidth(contextMaxWidth), s.NoShrink(true), s.Gap(0), s.MinHeight(func() float32 { return pane.Get().Height }))
		size := charts.Size()
		layout := ui.NewMemo(func() trendLayout {
			width := size.Get().Width - 2*contextPad
			return trendLayout{stacked: width < stacked, paired: width < trendPaired, low: pane.Get().Height < trendLow}
		})
		charts.Children(func() { main(layout) })
		under(charts)
	})
}

// trendNotesButton builds the button of the header that opens the notes.
func (a *App) trendNotesButton(key string, open *ui.Signal[bool]) {
	a.iconButton(key, iconAbout, "How it’s measured").Expanded(open.Get).OnClick(func() { open.Set(!open.Peek()) })
}

// trendNotes builds the notes on how a view measures, and scrolls to them.
func (a *App) trendNotes(notes []string) {
	block := a.block().Key("notes").Style(s.NoShrink(true), s.Padding(trendNotePad), s.Gap(gapTight), s.Margin(0, 0, contextPad-gapTight, 0)).Children(func() {
		for _, note := range notes {
			ui.Text(note).Style(s.FontSize(sizeCaption), s.TextColor(a.look.text2))
		}
	})
	block.ScrollIntoView(ui.ScrollIntoViewOptions{})
}

// trendNothing stands in place of the charts while there is nothing to draw,
// and says why. more builds what comes after.
func (a *App) trendNothing(mark *ui.SVG, title string, why func() string, more func()) {
	ui.Column().Key("nothing").Style(s.Grow(1), s.MinHeight(trendEmpty), s.Align(s.Center), s.Justify(s.Center), s.Gap(gapLoose)).Children(func() {
		a.mark(mark, a.look.text2, trendEmptyIcon)
		contextHeading(title)
		ui.Text(why).Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.TextAlign(s.Center))
		if more != nil {
			more()
		}
	})
}

// trendTitle is the name of a chart and its reading. A reading of nothing takes
// no room but least, and a note stands after it, which gives way to what stands
// at the right when it cuts.
type trendTitle struct {
	mark       *ui.SVG
	ink        s.Color
	name, unit string
	read       func() string
	least      float32
	note       func() string
	cuts       bool
}

// trendHeading builds the title of a chart and what stands at its right, which
// a narrow view puts under the title.
func (a *App) trendHeading(t trendTitle, l trendLayout, over float32, beside func()) {
	line := s.Of(s.MinHeight(trendHeadTall), s.NoShrink(true), s.Gap(gapLoose))
	if !l.stacked {
		ui.Row().Style(line, s.Margin(over, 0, 0, 0)).Children(func() {
			a.trendTitle(t, l)
			ui.Spacer()
			beside()
		})
		return
	}
	ui.Column().Style(s.NoShrink(true), s.Margin(over, 0, 0, 0)).Children(func() {
		ui.Row().Style(line).Children(func() { a.trendTitle(t, l) })
		ui.Row().Style(line, s.Margin(0, 0, 0, -gapTight)).Children(beside)
	})
}

func (a *App) trendTitle(t trendTitle, l trendLayout) {
	a.mark(t.mark, t.ink, trendHeadIcon)
	contextHeading(t.name)
	note := func() {
		if t.note != nil {
			text := a.figuresOf(t.note, a.look.text2)
			if t.cuts {
				text.Style(s.NoShrink(false), s.Shrink(1), s.MinWidth(0))
			}
		}
	}
	if l.stacked {
		note()
		ui.Spacer()
	}
	ui.Row().Style(s.Align(s.Baseline), s.Gap(gapTight-2), s.Margin(0, 0, 0, gapTight), s.NoShrink(t.cuts), s.When(func() bool { return !l.stacked }, s.MinWidth(t.least))).Children(func() {
		ui.Text(t.read).Label(func() string { return strings.TrimSpace(t.name + " " + t.read()) }).
			Style(s.FontSize(trendReadSize), s.FontWeight(weightMedium), s.TextColor(func() s.Color {
				if t.read() == notKnown {
					return a.look.muted
				}
				return a.look.text
			}), s.LetterSpacing(trendTrack), s.FontFeatures("tnum"), s.SingleLine(true))
		ui.Show(func() bool { return t.unit != "" && t.read() != notKnown }, func() { a.figures(t.unit, a.look.text2) })
	})
	if !l.stacked {
		note()
	}
}

// trendChoice makes b the button at the right of a view that names what its
// charts show and opens the way to choose it.
func (a *App) trendChoice(b ui.Element, name func() string, open *ui.Signal[bool]) ui.Element {
	return b.Style(s.Height(controlHeight), s.NoShrink(true), s.Padding(0, padControl), s.Margin(0, -padControl, 0, 0), s.Radius(radiusControl), s.Gap(gapTight), ground).
		Children(func() {
			a.mark(clockIcon, a.look.text2, iconSize)
			a.figuresOf(name, a.look.text2)
			a.openChevron(open)
		})
}

// openChevron builds the mark of a button that opens a panel: it points down
// while the panel is closed and up while it is open.
func (a *App) openChevron(open *ui.Signal[bool]) {
	ui.Show(open.Get, func() { a.mark(iconFold, a.look.text2, trendFigureIcon) }, func() { a.mark(iconDown, a.look.text2, trendFigureIcon) })
}

// trendList builds a list under the charts, closed by the button that leads
// back to them, and scrolls to it.
func (a *App) trendList(title string, open *ui.Signal[bool], rows func()) {
	list := ui.Column().Key("list").Style(inspectionColumn, s.MaxWidth(contextMaxWidth), s.Padding(0, contextPad, contextPad, contextPad), s.NoShrink(true)).Children(func() {
		a.block().Style(s.Padding(trendNotePad)).Children(func() {
			ui.Row().Style(s.Margin(0, 0, gapLoose, 0)).Children(func() {
				ui.Text(title).Style(s.FontSize(sizeCaption), s.FontWeight(weightBold))
				ui.Spacer()
				a.textButton("list-back", "Back to charts", nil, nil).Style(s.FontSize(sizeCaption), s.Margin(0, -padControl, 0, 0)).OnClick(func() { open.Set(false) })
			})
			rows()
		})
	})
	list.ScrollIntoView(ui.ScrollIntoViewOptions{})
}

// trendRow is the look of a row of the list under the charts.
var trendRow = s.Of(s.Height(trendRowTall), s.Padding(0, gapTight), s.Margin(0, -gapTight), s.Radius(radiusPick), ground)
