package window

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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

// The sizes of a figure under a chart, in points.
const (
	trendFigureSize = 19
	trendFigureIcon = 14
	trendFigureHead = 20
	trendTrack      = -0.4
)

// trendLayout is how a narrow view arranges its parts: what stands beside the
// name of a chart stacked under it, and the figures in pairs. low says the pane
// has no height to keep a part in view while the rest scrolls.
type trendLayout struct{ stacked, paired, low bool }

// trendPage builds a view with charts, as high as the pane or higher, which
// scrolls. The headings stack under the width stacked. main builds the charts,
// and under builds what stands below them, given their element.
func trendPage(key string, stacked float32, main func(layout ui.Reader[trendLayout]), under func(charts ui.Element)) {
	scroll := pagePane(ui.ScrollView().Key(key), ui.NewScrollState())
	pane := scroll.Size()
	scroll.Children(func() {
		charts := ui.Column().Style(inspectionColumn, s.MaxWidth(inspectionMost), s.NoShrink(true), s.Gap(0), s.MinHeight(func() float32 { return pane.Get().Height }))
		size := charts.Size()
		layout := ui.NewMemo(func() trendLayout {
			width := size.Get().Width - 2*inspectionPad
			return trendLayout{stacked: width < stacked, paired: width < trendPaired, low: pane.Get().Height < trendLow}
		})
		charts.Children(func() { main(layout) })
		under(charts)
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
func (k *kit) trendHeading(t trendTitle, l trendLayout, over float32, beside func()) {
	line := s.Of(s.MinHeight(trendHeadTall), s.NoShrink(true), s.Gap(gapLoose))
	if !l.stacked {
		ui.Row().Style(line, s.Margin(over, 0, 0, 0)).Children(func() {
			k.trendTitle(t, l)
			ui.Spacer()
			beside()
		})
		return
	}
	ui.Column().Style(s.NoShrink(true), s.Margin(over, 0, 0, 0)).Children(func() {
		ui.Row().Style(line).Children(func() { k.trendTitle(t, l) })
		ui.Row().Style(line, s.Margin(0, 0, 0, -gapTight)).Children(beside)
	})
}

// trendTitle builds the name of a chart, its reading and its note, which takes a
// place of its own when the view is narrow.
func (k *kit) trendTitle(t trendTitle, l trendLayout) {
	k.mark(t.mark, t.ink, trendHeadIcon)
	heading(t.name)
	note := func() {
		if t.note != nil {
			text := k.figuresOf(t.note, k.look.text2)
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
					return k.look.muted
				}
				return k.look.text
			}), s.LetterSpacing(trendTrack), s.FontFeatures("tnum"), s.SingleLine(true))
		ui.Show(func() bool { return t.unit != "" && t.read() != notKnown }, func() { k.figures(t.unit, k.look.text2) })
	})
	if !l.stacked {
		note()
	}
}

// trendChoice makes b the button at the right of a view that names what its
// charts show and opens the way to choose it.
func (k *kit) trendChoice(b ui.Element, name func() string, open *ui.Signal[bool]) {
	b.Style(s.Height(controlHeight), s.NoShrink(true), s.Padding(0, padControl), s.Margin(0, -padControl, 0, 0), s.Radius(radiusControl), s.Gap(gapTight), ground).
		Children(func() {
			k.mark(iconClock, k.look.text2, iconSize)
			k.figuresOf(name, k.look.text2)
			k.openChevron(open)
		})
}

// trendNothing stands in place of the charts while there is nothing to draw,
// and says why. more builds what comes after.
func (k *kit) trendNothing(mark *ui.SVG, title string, why func() string, more func()) {
	ui.Column().Key("nothing").Style(s.Grow(1), s.MinHeight(trendEmpty), s.Align(s.Center), s.Justify(s.Center), s.Gap(gapLoose)).Children(func() {
		k.mark(mark, k.look.text2, trendEmptyIcon)
		heading(title)
		ui.Text(why).Style(s.FontSize(sizeUI), s.TextColor(k.look.text2), s.TextAlign(s.Center))
		if more != nil {
			more()
		}
	})
}

// trendNotesButton builds the button of the header that opens the notes.
func (k *kit) trendNotesButton(key string, open *ui.Signal[bool]) {
	k.iconButton(key, iconAbout, "How it’s measured").Expanded(open.Get).OnClick(func() { open.Set(!open.Peek()) })
}

// trendNotes builds the notes on how a view measures, and scrolls to them.
func (k *kit) trendNotes(notes []string) {
	block := k.block().Key("notes").Style(s.NoShrink(true), s.Padding(trendNotePad), s.Gap(gapTight), s.Margin(0, 0, inspectionPad-gapTight, 0)).Children(func() {
		for _, note := range notes {
			ui.Text(note).Style(s.FontSize(sizeCaption), s.TextColor(k.look.text2))
		}
	})
	block.ScrollIntoView(ui.ScrollIntoViewOptions{})
}

// trendFigures builds the figures under the charts in one row, or in pairs. Each
// takes the style build is given.
func trendFigures(l trendLayout, build func(each s.Attr)) {
	row := ui.Row().Key("figures").Style(s.Align(s.Start), s.Justify(s.SpaceBetween), s.NoShrink(true), s.Margin(trendFiguresOver, 0, 0, 0))
	each := s.Of()
	if l.paired {
		row.Style(s.Wrap(true), s.GapY(trendRowGap))
		each = s.Width(s.Percent(percent * half))
	}
	row.Children(func() { build(each) })
}

// trendDot builds the round mark of a part of a chart in its color.
func trendDot(ink s.Color) {
	ui.Box().Style(s.Width(swatchSize), s.Height(swatchSize), s.Radius(swatchSize/2), s.NoShrink(true), s.Background(ink))
}

// trendFigure builds one figure under a chart: head builds its name, and under
// it stand the value and its unit.
func (k *kit) trendFigure(head func(), value, unit func() string) ui.Element {
	return ui.Column().Style(s.NoShrink(true), s.MinWidth(0)).Children(func() {
		ui.Row().Style(s.Height(trendFigureHead)).Children(head)
		ui.Row().Style(s.Align(s.Baseline), s.Gap(gapTight-2)).Children(func() {
			ui.Text(value).Style(s.FontSize(trendFigureSize), s.FontWeight(weightMedium), s.LetterSpacing(trendTrack), s.FontFeatures("tnum"), s.SingleLine(true))
			k.figuresOf(unit, k.look.text2)
		})
	})
}

// trendFigureName builds the name of a figure after its icon.
func (k *kit) trendFigureName(mark *ui.SVG, name string) {
	ui.Row().Style(s.Gap(gapTight)).Children(func() {
		k.mark(mark, k.look.text2, trendFigureIcon)
		k.figures(name, k.look.text2)
	})
}

// trendFigureButton builds the name of a figure as the button that opens its
// list.
func (k *kit) trendFigureButton(mark *ui.SVG, name string, open *ui.Signal[bool]) {
	ui.ButtonBase().Key(name).Label(name).Expanded(open.Get).
		Style(s.Height(trendFigureHead), s.Padding(0, gapTight), s.Margin(0, -gapTight), s.Radius(radiusPick), s.Gap(gapTight), ground).
		OnClick(func() { open.Set(!open.Peek()) }).
		Children(func() {
			k.trendFigureName(mark, name)
			k.openChevron(open)
		})
}

// trendList builds a list under the charts, closed by the button that leads
// back to them, and scrolls to it.
func (k *kit) trendList(title string, open *ui.Signal[bool], rows func()) {
	list := ui.Column().Key("list").Style(inspectionColumn, s.MaxWidth(inspectionMost), s.Padding(0, inspectionPad, inspectionPad, inspectionPad), s.NoShrink(true)).Children(func() {
		k.block().Style(s.Padding(trendNotePad)).Children(func() {
			ui.Row().Style(s.Margin(0, 0, gapLoose, 0)).Children(func() {
				ui.Text(title).Style(s.FontSize(sizeCaption), s.FontWeight(weightBold))
				ui.Spacer()
				k.textButton("list-back", "Back to charts", nil, nil).Style(s.FontSize(sizeCaption), s.Margin(0, -padControl, 0, 0)).OnClick(func() { open.Set(false) })
			})
			rows()
		})
	})
	list.ScrollIntoView(ui.ScrollIntoViewOptions{})
}

// trendRow is the look of a row of the list under the charts.
var trendRow = s.Of(s.Height(trendRowTall), s.Padding(0, gapTight), s.Margin(0, -gapTight), s.Radius(radiusPick), ground)
