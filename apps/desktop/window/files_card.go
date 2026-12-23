package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The measures of the small and the medium card of the files, in points.
const (
	// listOver is the room between the title and what is under it, and
	// listTrim what the last line has to spare over the card's foot.
	listOver = 6
	listTrim = 2
	// kindRow is the height of the line of one kind.
	kindRow = 20
	// totalApart is the room between a count of files and one of lines, and
	// linesApart between the lines added and those removed.
	totalApart = 16
	linesApart = 8
)

// filesTitle names the card of the files.
const filesTitle = "Files"

// kindFrame is the frame of the icon of every kind of change.
const kindFrame = `<rect x="2.5" y="2.5" width="11" height="11" rx="2.6"/>`

// kindIcons are the icons of the kinds.
var kindIcons = [kindCount]*ui.SVG{
	icon(kindFrame + `<path d="M8 5.6v4.8M5.6 8h4.8"/>`),
	icon(kindFrame + `<circle cx="8" cy="8" r="1.7" fill="currentColor" stroke="none"/>`),
	icon(kindFrame + `<path d="M5.6 8h4.8"/>`),
	contextEye,
}

// kindInks are the colors of the kinds.
func (v *filesView) kindInks() [kindCount]s.Color {
	a := v.a
	return [kindCount]s.Color{a.look.ok, a.look.text2, a.look.bad, a.look.text2}
}

// kindMark builds the icon of a kind of change.
func (v *filesView) kindMark(kind int, size float32) {
	v.a.mark(kindIcons[kind], v.kindInks()[kind], size)
}

// kindTallies are the kinds that hold a file, as the card counts them.
func (v *filesView) kindTallies(now changeSum) []tally { return now.tallies(v.kindInks()) }

// filesCard is the card of the files the conversation changed or read: how many
// of each kind, from the medium size on with the lines added and removed, and
// in the large one every file. A click opens the files.
func filesCard() cardKind {
	return cardKind{
		name: cardFiles, title: filesTitle, icon: iconFolder, place: placeSidebar, size: cardLarge,
		speaks: func(a *App) bool { return a.files.changes.Get().sum.total().files > 0 },
		body: func(a *App, _ *conversation, card CardPref) {
			if card.Size == cardLarge {
				a.files.filesWhole()
				return
			}
			ui.DynamicOn(func() changeSum { return a.files.changes.Get().sum }, func(now changeSum) { a.files.filesFace(card, now) })
		},
		tall: func(a *App, card CardPref, wide float32) float32 { return a.files.filesBody(card, wide) },
		line: func(a *App) float32 { return a.files.filesLine() },
		page: cardPage{view: func(a *App, _ *conversation, _ string) chartView {
			return listPage(a.files.filesDetails, s.When(a.files.hasDiffs, s.MaxWidth(inspectionMost)))
		}},
	}
}

// filesFace builds what the small and the medium card of the files show.
func (v *filesView) filesFace(card CardPref, now changeSum) {
	tallies := v.kindTallies(now)
	switch {
	case card.Size == cardMedium:
		v.kindsTable(now, tallies)
	case card.Place == placeComposer:
		v.a.lineFace(filesTitle, tallies)
	default:
		total := now.total().files
		fit, gap, apart := smallFits(tallies, total)
		v.a.smallFaceWith(filesTitle, total, fit, gap, apart)
	}
}

// filesBody is the height of what a medium or large card of the files of the
// given width shows under its title.
func (v *filesView) filesBody(c CardPref, wide float32) float32 {
	now := v.changes.Get()
	rows := float32(len(now.sum.held())) * kindRow
	if c.Size == cardLarge {
		rows = listHeight(len(now.rows()), listColumns(inside(wide)), listShown)
	}
	return listOver + rows - listTrim
}

// filesLine is the width of what the small card over the composer says.
func (v *filesView) filesLine() float32 {
	return tallyWidth(filesTitle, v.kindTallies(v.changes.Get().sum))
}

// kindsTable builds the medium card: the total, and under it a line for each
// kind. A column of numbers is as wide as its widest one.
func (v *filesView) kindsTable(now changeSum, tallies []tally) {
	a := v.a
	held := now.held()
	column := func(apart float32, first func(), each func(at int)) ui.Element {
		return ui.Column().Style(s.Margin(0, 0, 0, apart), s.Align(s.End), s.NoShrink(true)).Children(func() {
			ui.Row().Style(s.Height(cardHead), s.Margin(0, 0, listOver, 0), s.NoShrink(true)).Children(first)
			for at := range held {
				ui.Row().Style(s.Height(kindRow), s.NoShrink(true)).Children(func() { each(at) })
			}
		})
	}
	all := now.total()
	ui.Row().Style(s.Align(s.Start), cardActive(s.Padding(0, cardIconSlot, 0, 0))).Children(func() {
		column(0, func() { a.counted(filesTitle, all.files) }, func(at int) { a.tallyCell(tallies[at], iconSize, kindGap) }).Style(s.Align(s.Start), s.Grow(1))
		if all.added > 0 {
			column(totalApart, func() { v.addedTotal(all) }, func(at int) { a.figures(now.kinds[held[at]].up(), a.look.muted) })
		}
		if all.removed > 0 {
			column(linesApart, func() { v.removedTotal(all) }, func(at int) { a.figures(now.kinds[held[at]].down(), a.look.muted) })
		}
	})
}

// filesWhole builds the large card: the total, and under it every file.
func (v *filesView) filesWhole() {
	ui.DynamicOn(func() changeCount { return v.changes.Get().sum.total() }, func(all changeCount) {
		ui.Row().Style(s.Height(cardHead), s.NoShrink(true), cardActive(s.Padding(0, cardIconSlot, 0, 0))).Children(func() {
			v.a.counted(filesTitle, all.files)
			v.changeTotals(all)
		})
	})
	v.a.cards.rowsBox(cardFiles, v.filesList)
}

// changeTotals builds, at the end of its row, the lines added and removed.
func (v *filesView) changeTotals(all changeCount) {
	ui.Spacer()
	ui.Row().Style(s.Gap(linesApart)).Children(func() {
		v.addedTotal(all)
		v.removedTotal(all)
	})
}

// addedTotal builds the lines added to every file, and nothing when there are none.
func (v *filesView) addedTotal(all changeCount) {
	if all.added > 0 {
		v.a.figures(all.up(), v.a.look.ok).Style(stressed)
	}
}

// removedTotal builds the lines removed from every file, and nothing when there are none.
func (v *filesView) removedTotal(all changeCount) {
	if all.removed > 0 {
		v.a.figures(all.down(), v.a.look.bad).Style(stressed)
	}
}

// filesDetails builds what a click on the card opens: the counts, and under them
// the files beside the diff of the selected one, or the files alone while none
// changed.
func (v *filesView) filesDetails() {
	a := v.a
	ui.DynamicOn(func() changeSum { return v.changes.Get().sum }, func(sum changeSum) {
		total := sum.total()
		a.inspectionCounts(plural(total.files, "file"), sum.words(), v.kindTallies(sum), func() { v.changeTotals(total) })
	})
	cv, target := a.convs.current(), a.panes.inspection.Peek().item
	ui.Show(v.hasDiffs, func() { v.fileReview(cv, target) }, func() {
		v.filesPage(func(f timeline.FileChange) { v.fileCell(f, nil) }, func(it usedItem) {
			a.cards.usedLine(cardFiles, it, func() string { return v.folderOf(it.detail) })
		})
	})
}

// hasDiffs reports whether the page of the files has a change to show.
func (v *filesView) hasDiffs() bool { return len(v.changes.Get().files) > 0 }
