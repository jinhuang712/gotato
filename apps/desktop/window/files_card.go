package window

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The measures of the small and the medium card of the changed files, in
// points.
const (
	// filesOver is the room between the title and what is under it, and
	// filesTrim what the last line has to spare over the card's foot.
	filesOver = 6
	filesTrim = 2
	// kindRow is the height of the line of one kind of change, kindGap the
	// room between its icon and its count, and kindApart between two kinds in
	// one line.
	kindRow   = 20
	kindGap   = 6
	kindApart = 10
	// kindSmall is the size of the icon of a kind in a small card of the
	// sidebar, smallGap and smallApart the room around it, and tightGap and
	// tightApart the same for more than tightOver files, whose counts are
	// longer.
	kindSmall  = 12
	smallGap   = 3
	smallApart = 9
	tightOver  = 99
	tightGap   = 2
	tightApart = 6
	// totalApart is the room between a count of files and one of lines, and
	// linesApart between the lines added and those removed.
	totalApart = 16
	linesApart = 8
)

// filesTitle names the card of the changed files.
const filesTitle = "Changed files"

// kindFrame is the frame of the icon of every kind of change.
const kindFrame = `<rect x="2.5" y="2.5" width="11" height="11" rx="2.6"/>`

// kindIcons are the icons of the kinds of change.
var kindIcons = [kindCount]*ui.SVG{
	icon(kindFrame + `<path d="M8 5.6v4.8M5.6 8h4.8"/>`),
	icon(kindFrame + `<circle cx="8" cy="8" r="1.7" fill="currentColor" stroke="none"/>`),
	icon(kindFrame + `<path d="M5.6 8h4.8"/>`),
}

// stressed sets a total apart from what it counts.
var stressed = s.FontWeight(s.Weight(weightMedium))

// kindMark builds the icon of a kind of change.
func (a *App) kindMark(kind int, size float32) {
	ink := [kindCount]s.Color{a.look.ok, a.look.text2, a.look.bad}[kind]
	ui.Icon(kindIcons[kind]).Style(s.Width(size), s.Height(size), s.NoShrink(true), s.TextColor(ink))
}

// filesCard is the card of the files the conversation changed: how many of
// each kind, from the medium size on with the lines added and removed, and in
// the large one every file. A click opens the files.
func (a *App) filesCard(card CardPref) cardFace {
	return cardFace{
		label: "Changed files card",
		body: func() {
			if card.Size == cardLarge {
				a.filesWhole()
				return
			}
			ui.DynamicOn(func() changeSum { return a.changes.Get().sum }, func(now changeSum) { a.filesFace(card, now) })
		},
		details: func(*ui.Signal[bool]) { a.filesDetails() },
	}
}

// filesFace builds what the small and the medium card of the changed files
// show.
func (a *App) filesFace(card CardPref, now changeSum) {
	switch {
	case card.Size == cardMedium:
		a.kindsTable(now)
	case card.Place == placeComposer:
		ui.Row().Style(s.Height(s.Fill), s.Gap(kindApart)).Children(func() {
			a.figures(filesTitle, a.look.text2)
			a.kindsLine(now, iconSize, kindGap)
		})
	default:
		files := now.total().files
		gap, apart := float32(smallGap), float32(smallApart)
		if files > tightOver {
			gap, apart = tightGap, tightApart
		}
		a.cardFigure(filesTitle, fmt.Sprint(files), "", a.look.text)
		ui.Row().Style(s.Height(cardHead), s.NoShrink(true), s.Gap(apart)).Children(func() { a.kindsLine(now, kindSmall, gap) })
	}
}

// filesLineWidth is the width of what the small card over the composer says,
// with wide the width of a text in it.
func filesLineWidth(now changeSum, wide func(string) float32) float32 {
	all := wide(filesTitle)
	for _, kind := range now.held() {
		all += kindApart + iconSize + kindGap + wide(fmt.Sprint(now.kinds[kind].files))
	}
	return all
}

// figures builds one word or number of the card.
func (a *App) figures(text string, ink s.Color) ui.Element {
	return ui.Text(text).Style(s.FontSize(sizeCaption), s.TextColor(ink), s.SingleLine(true), s.NoShrink(true), s.FontFeatures("tnum"))
}

// kindsLine builds the kinds of change side by side.
func (a *App) kindsLine(now changeSum, size, gap float32) {
	for _, kind := range now.held() {
		a.kindCell(now, kind, size, gap)
	}
}

// kindCell builds one kind of change as its icon and how many files. The
// pointer on it says the kind in a word.
func (a *App) kindCell(now changeSum, kind int, size, gap float32) {
	ui.Row().Tooltip(now.word(kind)).Style(s.Gap(gap), s.NoShrink(true)).Children(func() {
		a.kindMark(kind, size)
		a.figures(fmt.Sprint(now.kinds[kind].files), a.look.text)
	})
}

// kindsTable builds the medium card: the total, and under it a line for each
// kind of change. A column of numbers is as wide as its widest one.
func (a *App) kindsTable(now changeSum) {
	column := func(apart float32, first func(), each func(kind int)) ui.Element {
		return ui.Column().Style(s.Margin(0, 0, 0, apart), s.Align(s.End), s.NoShrink(true)).Children(func() {
			ui.Row().Style(s.Height(cardHead), s.Margin(0, 0, filesOver, 0), s.NoShrink(true)).Children(first)
			for _, kind := range now.held() {
				ui.Row().Style(s.Height(kindRow), s.NoShrink(true)).Children(func() { each(kind) })
			}
		})
	}
	all := now.total()
	ui.Row().Style(s.Align(s.Start)).Children(func() {
		column(0, func() { a.filesCounted(all.files) }, func(kind int) { a.kindCell(now, kind, iconSize, kindGap) }).Style(s.Align(s.Start), s.Grow(1))
		if all.added > 0 {
			column(totalApart, func() { a.figures(all.up(), a.look.ok).Style(stressed) }, func(kind int) { a.figures(now.kinds[kind].up(), a.look.muted) })
		}
		if all.removed > 0 {
			column(linesApart, func() { a.figures(all.down(), a.look.bad).Style(stressed) }, func(kind int) { a.figures(now.kinds[kind].down(), a.look.muted) })
		}
	})
}

// filesCounted builds the name of the card and how many files it counts.
func (a *App) filesCounted(files int) {
	ui.Row().Style(s.Gap(gapLoose), s.NoShrink(true)).Children(func() {
		a.figures(filesTitle, a.look.text2)
		a.figures(fmt.Sprint(files), a.look.text).Style(stressed)
	})
}

// filesWhole builds the large card: the total, and under it every file.
func (a *App) filesWhole() {
	ui.DynamicOn(func() changeCount { return a.changes.Get().sum.total() }, func(all changeCount) {
		ui.Row().Style(s.Height(cardHead), s.NoShrink(true)).Children(func() {
			a.filesCounted(all.files)
			ui.Spacer()
			a.figures(all.up(), a.look.ok).Style(stressed)
			if all.removed > 0 {
				a.figures(all.down(), a.look.bad).Style(stressed, s.Margin(0, 0, 0, linesApart))
			}
		})
	})
	box := ui.Column().Style(s.Margin(filesOver, 0, 0, 0), s.NoShrink(true))
	size := box.Size()
	columns := ui.NewMemo(func() int {
		if wide := size.Get().Width; wide > 0 {
			return fileColumns(wide)
		}
		// Not laid out yet: the sidebar has room for one, and the composer for
		// two.
		if a.prefs.Get().card(cardChanged).Place == placeComposer {
			return maxColumns
		}
		return 1
	})
	box.Children(func() { a.filesList(columns.Get, filesShown) })
}

// filesDetails builds what a click on the card opens: the kinds of change in
// words, which the icons stand for, and every file.
func (a *App) filesDetails() {
	ui.Column().Style(s.Padding(menuPad/2, menuPad, menuPad/2, menuPad)).Children(func() {
		a.labelOf(func() string { return a.changes.Get().sum.words() })
		ui.Box().Style(s.Height(gapTight))
		a.filesList(func() int { return 1 }, filesTall)
	})
}
