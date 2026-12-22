package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The measures of the small and the medium card of the files, in points.
const (
	// filesOver is the room between the title and what is under it, and
	// filesTrim what the last line has to spare over the card's foot.
	filesOver = 6
	filesTrim = 2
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
func (a *App) kindInks() [kindCount]s.Color {
	return [kindCount]s.Color{a.look.ok, a.look.text2, a.look.bad, a.look.text2}
}

// kindMark builds the icon of a kind of change.
func (a *App) kindMark(kind int, size float32) {
	a.mark(kindIcons[kind], a.kindInks()[kind], size)
}

// kindTallies are the kinds that hold a file, as the card counts them.
func (a *App) kindTallies(now changeSum) []tally { return now.tallies(a.kindInks()) }

// filesCard is the card of the files the conversation changed or read: how many
// of each kind, from the medium size on with the lines added and removed, and
// in the large one every file. A click opens the files.
func (a *App) filesCard(card CardPref) cardFace {
	return cardFace{
		title: filesTitle,
		body: func() {
			if card.Size == cardLarge {
				a.filesWhole()
				return
			}
			ui.DynamicOn(func() changeSum { return a.changes.Get().sum }, func(now changeSum) { a.filesFace(card, now) })
		},
		details: a.filesDetails,
	}
}

// filesFace builds what the small and the medium card of the files show.
func (a *App) filesFace(card CardPref, now changeSum) {
	tallies := a.kindTallies(now)
	switch {
	case card.Size == cardMedium:
		a.kindsTable(now, tallies)
	case card.Place == placeComposer:
		a.lineFace(filesTitle, tallies)
	default:
		total := now.total().files
		fit, gap, apart := smallFits(tallies, total)
		a.smallFaceWith(filesTitle, total, fit, gap, apart)
	}
}

// filesBody is the height of what a medium or large card of the files of the
// given width shows under its title.
func (a *App) filesBody(c CardPref, wide float32) float32 {
	now := a.changes.Get()
	rows := float32(len(now.sum.held())) * kindRow
	if c.Size == cardLarge {
		rows = filesHeight(len(now.rows()), fileColumns(wide-2-2*cardPadX), filesShown)
	}
	return filesOver + rows - filesTrim
}

// filesLine is the width of what the small card over the composer says.
func (a *App) filesLine() float32 {
	return tallyWidth(filesTitle, a.kindTallies(a.changes.Get().sum), func(text string) float32 { return textWidth(text, sizeCaption) })
}

// kindsTable builds the medium card: the total, and under it a line for each
// kind. A column of numbers is as wide as its widest one.
func (a *App) kindsTable(now changeSum, tallies []tally) {
	held := now.held()
	column := func(apart float32, first func(), each func(at int)) ui.Element {
		return ui.Column().Style(s.Margin(0, 0, 0, apart), s.Align(s.End), s.NoShrink(true)).Children(func() {
			ui.Row().Style(s.Height(cardHead), s.Margin(0, 0, filesOver, 0), s.NoShrink(true)).Children(first)
			for at := range held {
				ui.Row().Style(s.Height(kindRow), s.NoShrink(true)).Children(func() { each(at) })
			}
		})
	}
	all := now.total()
	ui.Row().Style(s.Align(s.Start), cardActive(s.Padding(0, cardIconSlot, 0, 0))).Children(func() {
		column(0, func() { a.counted(filesTitle, all.files) }, func(at int) { a.tallyCell(tallies[at], iconSize, kindGap) }).Style(s.Align(s.Start), s.Grow(1))
		if all.added > 0 {
			column(totalApart, func() { a.figures(all.up(), a.look.ok).Style(stressed) }, func(at int) { a.figures(now.kinds[held[at]].up(), a.look.muted) })
		}
		if all.removed > 0 {
			column(linesApart, func() { a.figures(all.down(), a.look.bad).Style(stressed) }, func(at int) { a.figures(now.kinds[held[at]].down(), a.look.muted) })
		}
	})
}

// filesWhole builds the large card: the total, and under it every file.
func (a *App) filesWhole() {
	ui.DynamicOn(func() changeCount { return a.changes.Get().sum.total() }, func(all changeCount) {
		ui.Row().Style(s.Height(cardHead), s.NoShrink(true), cardActive(s.Padding(0, cardIconSlot, 0, 0))).Children(func() {
			a.counted(filesTitle, all.files)
			a.changeTotals(all)
		})
	})
	a.cards.rowsBox(cardFiles, a.filesList)
}

func (a *App) changeTotals(all changeCount) {
	ui.Spacer()
	ui.Row().Style(s.Gap(linesApart)).Children(func() {
		if all.added > 0 {
			a.figures(all.up(), a.look.ok).Style(stressed)
		}
		if all.removed > 0 {
			a.figures(all.down(), a.look.bad).Style(stressed)
		}
	})
}

// filesDetails builds what a click on the card opens: the counts, and under them
// the files beside the diff of the selected one, or the files alone while none
// changed.
func (a *App) filesDetails() {
	ui.DynamicOn(func() changeSum { return a.changes.Get().sum }, func(sum changeSum) {
		total := sum.total()
		a.inspectionCounts(plural(total.files, "file"), sum.words(), a.kindTallies(sum), func() { a.changeTotals(total) })
	})
	cv, target := a.conv(), a.inspection.Peek().item
	ui.Show(a.hasDiffs, func() { a.fileReview(cv, target) }, func() {
		a.filesPage(func(f timeline.FileChange) { a.fileCell(f, nil) }, func(it usedItem) {
			a.usedLine(cardFiles, it, func() string { return a.folderOf(it.Detail) })
		})
	})
}

// hasDiffs reports whether the page of the files has a change to show.
func (a *App) hasDiffs() bool { return len(a.changes.Get().files) > 0 }
