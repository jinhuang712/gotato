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
	// linesApart is the room between the lines added and those removed.
	linesApart = 8
)

// filesTitle names the card of the files.
const filesTitle = "Files"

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
			ui.DynamicOn(func() changeSum { return a.files.changes.Get().sum }, func(now changeSum) { filesFace(card, now) })
		},
		tall: func(a *App, card CardPref, wide float32) float32 { return a.files.filesBody(card, wide) },
		line: func(a *App) float32 { return a.files.filesLine() },
		page: cardPage{view: func(a *App, _ *conversation, _ string) chartView {
			return listPage(a.files.filesDetails, s.When(a.files.hasDiffs, s.MaxWidth(inspectionMost)))
		}},
	}
}

// filesFace builds what the small and the medium card of the files show.
func filesFace(card CardPref, now changeSum) {
	tallies := now.tallies()
	switch {
	case card.Size == cardMedium:
		fileKindsTable(now, tallies)
	case card.Place == placeComposer:
		lineFace(filesTitle, tallies)
	default:
		total := now.total().files
		fit, gap, apart := smallFits(tallies, total)
		smallFaceWith(filesTitle, total, fit, gap, apart)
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
	return tallyWidth(filesTitle, v.changes.Get().sum.tallies())
}

// fileKindsTable builds the medium card: the total, and under it a line for each
// kind. A column of numbers is as wide as its widest one.
func fileKindsTable(now changeSum, tallies []tally) {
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
		column(0, func() { counted(filesTitle, all.files) }, func(at int) { tallyCell(tallies[at], iconSize, kindGap) }).Style(s.Align(s.Start), s.Grow(1))
		if all.added > 0 {
			column(totalApart, func() { addedTotal(all) }, func(at int) { figures(now.kinds[held[at]].up(), colors.muted) })
		}
		if all.removed > 0 {
			column(linesApart, func() { removedTotal(all) }, func(at int) { figures(now.kinds[held[at]].down(), colors.muted) })
		}
	})
}

// filesWhole builds the large card: the total, and under it every file.
func (v *filesView) filesWhole() {
	ui.DynamicOn(func() changeCount { return v.changes.Get().sum.total() }, func(all changeCount) {
		ui.Row().Style(s.Height(cardHead), s.NoShrink(true), cardActive(s.Padding(0, cardIconSlot, 0, 0))).Children(func() {
			counted(filesTitle, all.files)
			changeTotals(all)
		})
	})
	v.a.cards.rowsBox(cardFiles, v.filesList)
}

// changeTotals builds, at the end of its row, the lines added and removed.
func changeTotals(all changeCount) {
	ui.Spacer()
	ui.Row().Style(s.Gap(linesApart)).Children(func() {
		addedTotal(all)
		removedTotal(all)
	})
}

// addedTotal builds the lines added to every file, and nothing when there are none.
func addedTotal(all changeCount) {
	if all.added > 0 {
		figures(all.up(), colors.ok).Style(stressed)
	}
}

// removedTotal builds the lines removed from every file, and nothing when there are none.
func removedTotal(all changeCount) {
	if all.removed > 0 {
		figures(all.down(), colors.bad).Style(stressed)
	}
}

// filesDetails builds what a click on the card opens: the counts, and under them
// the files beside the diff of the selected one, or the files alone while none
// changed.
func (v *filesView) filesDetails() {
	a := v.a
	ui.DynamicOn(func() changeSum { return v.changes.Get().sum }, func(sum changeSum) {
		total := sum.total()
		inspectionCounts(plural(total.files, "file"), sum.words(), sum.tallies(), func() { changeTotals(total) })
	})
	cv, target := a.convs.currentPeek(), a.panes.now.Peek().target.item
	ui.Show(v.hasDiffs, func() { v.fileReview(cv, target) }, func() {
		v.filesPage(func(f timeline.FileChange) { v.fileCell(f, nil) }, func(it usedItem) {
			a.cards.usedLine(cardFiles, it, func() string { return v.folderOf(it.detail) })
		})
	})
}

// hasDiffs reports whether the page of the files has a change to show.
func (v *filesView) hasDiffs() bool { return len(v.changes.Get().files) > 0 }
