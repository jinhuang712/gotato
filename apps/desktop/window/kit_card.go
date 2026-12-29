package window

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of what a card shows, in points.
const (
	// cardHead is the height of the first line of a card, and cardRow that of one
	// of its other lines. cardMarkGap is the room between the mark at the start of
	// a line and its text, and cardIconSlot the room the two take, which is the
	// same for a card's title and for its rows.
	cardHead     = 16
	cardRow      = 22
	cardMarkGap  = gapTight
	cardIconSlot = iconSize + cardMarkGap
	// sizeCardFigure is the figure of a small card, which trackFigure sets tight,
	// and sizeLeadFigure the one that leads a card's page.
	sizeCardFigure = 26
	trackFigure    = -0.4
	sizeLeadFigure = 22
	// cardBarUnder is the room under a bar, and totalApart that between two totals.
	cardBarUnder = 12
	totalApart   = 16
	// launchSize is the size of the icon of launchMark.
	launchSize = iconSize - 2
)

// The sizes of a row of a card's list, in points.
const (
	// listRow is the height of a row, listPad how far its ground reaches past its
	// text, and nameTop the room over its name.
	listRow = 38
	listPad = 6
	nameTop = 3
	// sizeUnder is the text under a row's name, and nameLine and underLine the
	// heights of a line as a multiple of its text.
	sizeUnder = 11
	nameLine  = 1.35
	underLine = 1.3
)

// The sizes and corner radii of the completion and failure marks, in points.
const (
	tickRound  = 13
	tickRadius = tickRound / 2.0
	tickSize   = 12
	failSize   = 7
	failRadius = failSize / 2.0
)

// The measures of the icons with counts that a card shows, in points.
const (
	// kindGap is the room between an icon and its count, and kindApart between
	// two of them in one line.
	kindGap   = 6
	kindApart = 10
	// kindSmall is the size of an icon in a small card of the sidebar, smallGap
	// the room between it and its count, smallApart that between two of them, and
	// tightGap and tightApart the same for a card that counts more than tightOver
	// in all or shows more than tightKinds icons, whose counts and icons take more
	// room.
	kindSmall  = 12
	smallGap   = 3
	smallApart = 9
	tightOver  = 99
	tightKinds = 3
	tightGap   = 2
	tightApart = 6
)

// stressed sets a total apart from what it counts.
var stressed = s.FontWeight(weightMedium)

// tally is one thing a card counts: its icon in its color, how many there are,
// and the word that says what they are.
type tally struct {
	mark *ui.SVG
	ink  s.Color
	n    int
	word string
}

// says writes a tally in words, "2 running".
func (t tally) says() string { return t.count() + " " + t.word }

// count writes how many there are.
func (t tally) count() string { return grouped(t.n) }

// wordsOf writes the tallies in words, "2 running, 1 done".
func wordsOf(tallies []tally) string {
	out := make([]string, len(tallies))
	for i, t := range tallies {
		out[i] = t.says()
	}
	return strings.Join(out, ", ")
}

// tallyWidth is the width of the title of a card and its tallies in one line.
func tallyWidth(title string, tallies []tally) float32 {
	all := textWidth(title, sizeCaption)
	for _, t := range tallies {
		all += kindApart + iconSize + kindGap + textWidth(t.count(), sizeCaption)
	}
	return all
}

// smallGaps are the room between an icon and its count and between two tallies
// in a small icon size: less for a card that counts many in all or shows many
// icons.
func smallGaps(total, kinds int) (gap, apart float32) {
	if total > tightOver || kinds > tightKinds {
		return tightGap, tightApart
	}
	return smallGap, smallApart
}

// headLine builds the first line of a card: its title, and at its end what tail
// builds.
func headLine(title string, tail func()) {
	headLineOf(func() string { return title }, tail)
}

// headLineOf is headLine with a title that follows what title reads.
func headLineOf(title func() string, tail func()) {
	ui.Row().Style(s.Height(cardHead), s.NoShrink(true), s.Gap(kindApart), cardHeading).Children(func() {
		figuresOf(title, colors.text2)
		ui.Spacer()
		tail()
	})
}

// lineFaceWith builds what a small card over the composer shows: its title, and what
// tail builds after it, in one line.
func lineFaceWith(title string, tail func()) {
	ui.Row().Style(s.Height(s.Fill), s.Gap(gapLoose)).Children(func() {
		figures(title, colors.text2).Style(s.Grow(1))
		tail()
	})
}

// totalFigure builds the total of a card at the end of its title.
func totalFigure(total string) func() {
	return func() { figures(total, colors.text).Style(stressed) }
}

// counted builds the name of a card and how many it counts.
func counted(title string, n int) {
	ui.Row().Style(s.Padding(0, 0, 0, cardIconSlot), s.Gap(gapLoose), s.NoShrink(true)).Children(func() {
		figures(title, colors.text2)
		figures(grouped(n), colors.text).Style(stressed)
	})
}

// cardFigure builds what a small card of the sidebar shows: its name, and
// under it one figure in the color ink, and what it is of, at the foot of a
// band of cardBand. The caller builds any line under the band. The figure is
// never cut: where the room is short, the unit is left out. The caller gives
// the figure in few characters, as thousands writes it.
func cardFigure(title, figure, of string, ink s.Color) {
	ui.Row().Style(s.Height(cardHead), s.NoShrink(true), s.Padding(0, 0, 0, cardIconSlot)).Children(func() {
		ui.Text(title).Style(s.FontSize(sizeCaption), s.TextColor(colors.text2), s.SingleLine(true), s.LetterSpacing(-0.2))
	})
	cardNumber(figure, of, ink)
}

// cardNumber draws the figure band beneath a small card heading.
func cardNumber(figure, of string, ink s.Color) {
	figureStyle := s.Of(s.FontSize(sizeCardFigure), s.FontWeight(weightMedium), s.LetterSpacing(trackFigure), s.FontFeatures("tnum"))
	if !figureFits(figure, of, figureStyle) {
		of = ""
	}
	ui.Column().Style(s.Height(cardBand), s.NoShrink(true), s.Justify(s.End)).Children(func() {
		ui.Row().Style(s.Gap(gapTight), s.NoShrink(true), s.Align(s.Baseline)).Children(func() {
			ui.Text(figure).Style(figureStyle, s.TextColor(ink), s.SingleLine(true), s.NoShrink(true))
			if of != "" {
				ui.Text(of).Style(s.FontSize(sizeUI), s.TextColor(colors.muted), s.SingleLine(true), s.NoShrink(true))
			}
		})
	})
}

// figureFits tells whether a figure in a style and the unit after it stand in
// the width of a small card.
func figureFits(figure, of string, style s.Attr) bool {
	wide := ui.ShapeText(figure, style, 0).Width
	if of != "" {
		wide += gapTight + textWidth(of, sizeUI)
	}
	return wide <= cardHalf-2*cardPadX
}

// tallyCell builds one tally as its icon and its count. The pointer on it says
// it in words.
func tallyCell(t tally, size, gap float32) {
	ui.Row().Tooltip(t.says()).Style(s.Gap(gap), s.NoShrink(true)).Children(func() {
		iconIn(t.mark, t.ink, size)
		figures(t.count(), colors.text)
	})
}

// tallyLine builds the tallies side by side, each as an icon of the given size
// and its count.
func tallyLine(tallies []tally, size, gap float32) {
	for _, t := range tallies {
		tallyCell(t, size, gap)
	}
}

// tallyTitle builds the first line of a medium card: its title, and at its end
// the tallies as small icons.
func tallyTitle(title string, tallies []tally) {
	total := 0
	for _, t := range tallies {
		total += t.n
	}
	gap, apart := smallGaps(total, len(tallies))
	headLine(title, func() {
		ui.Row().Style(s.Gap(apart), s.NoShrink(true)).Children(func() { tallyLine(tallies, kindSmall, gap) })
	})
}

// lineFace builds what a small card over the composer shows: its title and its
// tallies, in one line.
func lineFace(title string, tallies []tally) {
	lineFaceWith(title, func() {
		ui.Row().Style(s.Gap(kindApart), s.NoShrink(true)).Children(func() { tallyLine(tallies, iconSize, kindGap) })
	})
}

// smallFace builds what a small card of the sidebar shows: its title, the total
// as one figure, and under it the tallies.
func smallFace(title string, total int, tallies []tally) {
	gap, apart := smallGaps(total, len(tallies))
	smallFaceWith(title, total, tallies, gap, apart)
}

// smallFaceWith builds a small card of the sidebar as smallFace does, with the
// room between its icons and counts that the caller chose.
func smallFaceWith(title string, total int, tallies []tally, gap, apart float32) {
	cardFigure(title, grouped(total), "", colors.text)
	ui.Row().Style(s.Height(cardHead), s.NoShrink(true), s.Gap(apart)).Children(func() { tallyLine(tallies, kindSmall, gap) })
}

// inspectionCounts gives the full list the same numeric lead as Context.
// The named counts can wrap without shortening a file type or task state.
func inspectionCounts(total, label string, kinds []tally, extra func()) {
	ui.Column().Label(label).Style(s.NoShrink(true), s.Gap(cardBarUnder), s.Margin(0, 0, cardBarUnder, 0)).Children(func() {
		measurementHeading(func() string { return total }, extra)
		// With files of one kind, the total and the heading of the list say it.
		if len(kinds) > 1 {
			ui.Row().Style(s.Wrap(true), s.Gap(totalApart)).Children(func() {
				for _, t := range kinds {
					ui.Row().Style(s.Gap(kindGap), s.NoShrink(true)).Children(func() {
						iconIn(t.mark, t.ink, iconSize)
						figures(capitalized(t.word), colors.text2)
						figures(t.count(), colors.text).Style(stressed)
					})
				}
			})
		}
	})
}

// leadFigure is the look of the figure that leads a card's page.
var leadFigure = s.Of(s.FontSize(sizeLeadFigure), s.FontWeight(weightMedium), s.FontFeatures("tnum"))

// measurementHeading leads an expanded card with its value and related figures.
func measurementHeading(value func() string, extra func()) {
	ui.Row().Style(s.Gap(gapLoose), s.NoShrink(true)).Children(func() {
		ui.Text(value).Style(leadFigure)
		if extra != nil {
			extra()
		}
	})
}

// rowsHead builds the heading of a group, with so much room over it: its name,
// and its count at the end.
func rowsHead(name string, count int, over float32) {
	ui.Column().Style(s.Padding(over, listPad, 0, listPad)).Children(func() {
		headingRow(name, func() { figures(grouped(count), colors.muted) })
	})
}

// rowCell builds the button of one row of a card, with the ground the pointer
// fills it with: hover, or none for a row that does nothing. key names it
// among its siblings and label to a screen reader.
func rowCell(key, label string, hover s.Attr) ui.Element {
	cell := ui.ButtonBase().Key(key).Label(label)
	return cell.Style(s.Height(listRow), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(gapLoose), s.Padding(0, listPad), s.Radius(radiusControl-cardPadX/2), s.Align(s.Start), s.Justify(s.Start), hover)
}

// rowLead builds the start of a row: its icon, and gap after it what text builds,
// which takes the room up to the end of the row.
func rowLead(mark *ui.SVG, ink s.Color, gap float32, text func()) {
	ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(gap), s.Align(s.Start)).Children(func() {
		ui.Box().Style(s.Padding(factTop, 0, 0, 0), s.NoShrink(true)).Children(func() { iconIn(mark, ink, iconSize) })
		text()
	})
}

// rowText builds the name of a row in the color ink, and under it the text sub
// reads, with more as its look.
func rowText(name string, ink s.Color, sub func() string, more s.Attr) {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(nameTop, 0, 0, 0)).Children(func() {
		ui.Text(name).Style(s.FontSize(sizeUI), s.LineHeight(nameLine), s.TextColor(ink), s.SingleLine(true)).TruncateMiddle()
		ui.Text(sub).Style(s.FontSize(sizeUnder), s.LineHeight(underLine), s.TextColor(colors.muted), s.SingleLine(true), more).TruncateMiddle()
	})
}

// launchMark builds the icon at the end of a row that opens a file, which shows
// while the row is under the pointer or has the focus.
func launchMark() {
	ui.Icon(iconLaunch).Style(s.Width(launchSize), s.Height(launchSize), s.NoShrink(true), s.TextColor(colors.text2),
		onItsRow)
}

// iconTick is the tick in the mark of a result that is new.
var iconTick = icon(`<path d="m4.6 8.3 2.3 2.3 4.5-4.9"/>`)

// stateMark builds the mark of a state: a ring, a tick or a dot,
// each with the state's word, so that color alone never tells it. An idle card
// has none.
func stateMark(state cardState) {
	var mark ui.Element
	ink := cardSigns[state].ink
	switch state {
	case cardRunning:
		mark = ui.Icon(iconNow).Style(s.Width(headIcon), s.Height(headIcon), s.NoShrink(true), s.TextColor(ink))
	case cardDone:
		mark = ui.Box().Style(s.Width(tickRound), s.Height(tickRound), s.Radius(tickRadius), s.Background(ink), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(iconTick).Style(s.Width(tickSize), s.Height(tickSize), s.TextColor(colors.chrome))
		})
	case cardFailed:
		mark = ui.Box().Style(s.Width(failSize), s.Height(failSize), s.Radius(failRadius), s.Background(ink))
	default:
		return
	}
	mark.Label(cardSigns[state].name)
}
