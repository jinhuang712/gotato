package window

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// pagePane gives a pane that scrolls a page its place, the room its row or
// column has left, and the fade toward an end with more past it.
func pagePane(pane ui.Element, place *ui.ScrollState) ui.Element {
	pane.TrackScroll(place).Style(s.Grow(1), s.MinHeight(0))
	fadeMore(pane, place, edgeFade)
	return pane
}

// settingsScroll builds a page of Settings, which scrolls in its column.
func (k *kit) settingsScroll(body func()) {
	pagePane(ui.ScrollView(), ui.NewScrollState()).Style(s.MinWidth(0)).Children(func() {
		k.settingsColumn(ui.Column()).Children(body)
	})
}

// settingsColumn shapes the column a page is drawn in, centered as the
// conversation's.
func (*kit) settingsColumn(col ui.Element) ui.Element {
	return col.Style(s.Width(s.Fill), s.MaxWidth(columnWidth+2*settingsPad), s.Margin(0, s.AutoMargin), s.Padding(sidePad, settingsPad, settingsPad, settingsPad))
}

// inspectionColumn shapes the column a card's page is drawn in.
var inspectionColumn = s.Of(s.Width(s.Fill), s.MaxWidth(columnWidth), s.Margin(0, s.AutoMargin), s.Padding(inspectionGap, inspectionPad, inspectionPad, inspectionPad), s.Gap(gapLoose))

// inspectionPage builds a page that scrolls as a whole, as wide as wide at most.
func inspectionPage(wide float32, contents func()) {
	pagePane(ui.ScrollView(), ui.NewScrollState()).Children(func() {
		ui.Column().Style(inspectionColumn, s.MaxWidth(wide)).Children(contents)
	})
}

// sectionHeadHeight is the height of a page section title row, in points.
const sectionHeadHeight = cardRow + 4

// section builds one section of a page: a title and its lines under it. It
// has no ground and no edge.
func (*kit) section(title string, lines func()) {
	ui.Column().Children(func() {
		ui.Row().Style(s.Height(sectionHeadHeight)).Children(func() {
			ui.Text(title).Style(s.FontSize(sizeUI), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		})
		lines()
	})
}

// hint builds a quiet line of what a section holds when it holds nothing.
func (k *kit) hint(text string) {
	ui.Text(text).Style(s.FontSize(sizeUI), s.TextColor(k.look.muted), s.Padding(gapTight, 0))
}

// headingRow builds a heading with what right builds at its end, which may be
// nil.
func headingRow(title string, right func()) {
	ui.Row().Style(s.Height(controlHeight), s.Margin(0, 0, gapTight, 0)).Children(func() {
		heading(title)
		ui.Spacer()
		if right != nil {
			right()
		}
	})
}

// heading builds the title of a part of a page.
func heading(title string) {
	ui.Text(title).Style(s.FontSize(headingSize), s.FontWeight(weightBold), s.SingleLine(true), s.NoShrink(true))
}

// inspectionRow builds a row of a table that opens: line builds its columns,
// which stay in place, and body what shows under it.
func (k *kit) inspectionRow(key, title string, open *ui.Signal[bool], line, body func()) {
	row := k.foldButton(key, title, open).Style(s.Height(contextRowHeight), s.Padding(0, inspectionInset), s.Margin(0, -inspectionInset), s.Gap(contextRowGap))
	row.Children(func() {
		line()
		k.foldMark(open)
	})
	ui.Show(open.Get, func() {
		k.block().Style(s.Radius(radiusControl), s.Padding(cardPadY, cardPadX), s.Margin(gapTight/2, 0, inspectionInset, 0), s.Gap(gapTight)).Children(body)
	})
}

// inspectionName builds the name of a row, which takes the room the figures
// leave.
func inspectionName(name string) ui.Element {
	return ui.Text(name).Style(s.Grow(1), s.MinWidth(0), s.FontSize(sizeUI), s.SingleLine(true))
}

// foldButton builds the line that opens and closes what lies under it.
func (*kit) foldButton(key, label string, open *ui.Signal[bool]) ui.Element {
	return ui.ButtonBase().Key(key).Label(label).Expanded(open).
		Style(s.Justify(s.Start), s.Gap(gapTight), s.Radius(radiusControl), s.Cursor(s.CursorPointer), ground).
		OnClick(func() { open.Set(!open.Peek()) })
}

// foldMark builds the chevron of a foldButton, down while it is open.
func (k *kit) foldMark(open *ui.Signal[bool]) {
	ui.Show(open.Get, func() { k.mark(iconChevronDown, k.look.muted, iconSize) }, func() { k.mark(iconChevronRight, k.look.muted, iconSize) })
}

// openChevron builds the mark of a button that opens a panel: it points down
// while the panel is closed and up while it is open.
func (k *kit) openChevron(open *ui.Signal[bool]) {
	ui.Show(open.Get, func() { k.mark(iconChevronUp, k.look.text2, trendFigureIcon) }, func() { k.mark(iconChevronDown, k.look.text2, trendFigureIcon) })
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
