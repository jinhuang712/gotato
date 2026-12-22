package window

import (
	"fmt"
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The measures of the icons with counts that a card shows, in points.
const (
	// kindGap is the room between an icon and its count, and kindApart between
	// two of them in one line.
	kindGap   = 6
	kindApart = 10
	// kindSmall is the size of an icon in a small card of the sidebar, smallGap
	// and smallApart the room around it, and tightGap and tightApart the same
	// for a card that counts more than tightOver in all or shows more than
	// tightKinds icons, whose counts and icons take more room.
	kindSmall  = 12
	smallGap   = 3
	smallApart = 9
	tightOver  = 99
	tightKinds = 3
	tightGap   = 2
	tightApart = 6
)

// stressed sets a total apart from what it counts.
var stressed = s.FontWeight(s.Weight(weightMedium))

// tally is one thing a card counts: its icon in its color, how many there are,
// and the word that says what they are.
type tally struct {
	mark *ui.SVG
	ink  s.Color
	n    int
	word string
}

// says writes a tally in words, "2 running".
func (t tally) says() string { return fmt.Sprint(t.n, " ", t.word) }

// wordsOf writes the tallies in words, "2 running, 1 done".
func wordsOf(tallies []tally) string {
	out := make([]string, len(tallies))
	for i, t := range tallies {
		out[i] = t.says()
	}
	return strings.Join(out, ", ")
}

// mark builds an icon of the given size in a color.
func (a *App) mark(svg *ui.SVG, ink s.Color, size float32) {
	ui.Icon(svg).Style(s.Width(size), s.Height(size), s.NoShrink(true), s.TextColor(ink))
}

// figures builds one word or number of the card.
func (a *App) figures(text string, ink s.Color) ui.Element {
	return a.figuresOf(func() string { return text }, ink)
}

// figuresOf builds a word or number of the card that follows what text reads.
func (a *App) figuresOf(text func() string, ink s.Color) ui.Element {
	return ui.Text(text).Style(s.FontSize(sizeCaption), s.TextColor(ink), s.SingleLine(true), s.NoShrink(true), s.FontFeatures("tnum"))
}

// tallyLine builds the tallies side by side, each as an icon of the given size
// and its count.
func (a *App) tallyLine(tallies []tally, size, gap float32) {
	for _, t := range tallies {
		a.tallyCell(t, size, gap)
	}
}

// tallyCell builds one tally as its icon and its count. The pointer on it says
// it in words.
func (a *App) tallyCell(t tally, size, gap float32) {
	ui.Row().Tooltip(t.says()).Style(s.Gap(gap), s.NoShrink(true)).Children(func() {
		a.mark(t.mark, t.ink, size)
		a.figures(fmt.Sprint(t.n), a.look.text)
	})
}

// tallyWidth is the width of the title of a card and its tallies in one line,
// with wide the width of a text in it.
func tallyWidth(title string, tallies []tally, wide func(string) float32) float32 {
	all := wide(title)
	for _, t := range tallies {
		all += kindApart + iconSize + kindGap + wide(fmt.Sprint(t.n))
	}
	return all
}

// lineFace builds what a small card over the composer shows: its title and its
// tallies, in one line.
func (a *App) lineFace(title string, tallies []tally) {
	ui.Row().Style(s.Height(s.Fill), s.Gap(kindApart)).Children(func() {
		a.figures(title, a.look.text2).Style(s.Grow(1))
		a.tallyLine(tallies, iconSize, kindGap)
	})
}

// smallFace builds what a small card of the sidebar shows: its title, the total
// as one figure, and under it the tallies.
func (a *App) smallFace(title string, total int, tallies []tally) {
	gap, apart := smallGaps(total, len(tallies))
	a.smallFaceWith(title, total, tallies, gap, apart)
}

// smallFaceWith builds a small card of the sidebar as smallFace does, with the
// room between its icons and counts that the caller chose.
func (a *App) smallFaceWith(title string, total int, tallies []tally, gap, apart float32) {
	a.cardFigure(title, fmt.Sprint(total), "", a.look.text)
	ui.Row().Style(s.Height(cardHead), s.NoShrink(true), s.Gap(apart)).Children(func() { a.tallyLine(tallies, kindSmall, gap) })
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

// tallyTitle builds the first line of a medium card: its title, and at its end
// the tallies as small icons.
func (a *App) tallyTitle(title string, tallies []tally) {
	total := 0
	for _, t := range tallies {
		total += t.n
	}
	gap, apart := smallGaps(total, len(tallies))
	ui.Row().Style(cardHeading, s.Height(cardHead), s.NoShrink(true), s.Gap(gapLoose)).Children(func() {
		a.figures(title, a.look.text2)
		ui.Spacer()
		ui.Row().Style(s.Gap(apart), s.NoShrink(true)).Children(func() { a.tallyLine(tallies, kindSmall, gap) })
	})
}

// counted builds the name of a card and how many it counts.
func (a *App) counted(title string, n int) {
	ui.Row().Style(s.Padding(0, 0, 0, cardIconSlot), s.Gap(gapLoose), s.NoShrink(true)).Children(func() {
		a.figures(title, a.look.text2)
		a.figures(fmt.Sprint(n), a.look.text).Style(stressed)
	})
}

// textWidth is the width of a text in the size of a card's text, up to the next
// whole point.
func textWidth(text string, size float32) float32 {
	return float32(math.Ceil(float64(ui.ShapeText(text, s.Of(s.FontSize(size), s.FontFeatures("tnum")), 0).Width)))
}

// inspectionCounts gives the full list the same numeric lead as Context.
// The named counts can wrap without shortening a file type or task state.
func (a *App) inspectionCounts(total, label string, kinds []tally, extra func()) {
	ui.Column().Label(label).Style(s.NoShrink(true), s.Gap(cardBarUnder), s.Margin(0, 0, cardBarUnder, 0)).Children(func() {
		measurementHeading(func() string { return total }, extra)
		// With files of one kind, the total and the heading of the list say it.
		if len(kinds) > 1 {
			ui.Row().Style(s.Wrap(true), s.Gap(totalApart)).Children(func() {
				for _, k := range kinds {
					ui.Row().Style(s.Gap(kindGap), s.NoShrink(true)).Children(func() {
						a.mark(k.mark, k.ink, iconSize)
						a.figures(capitalized(k.word), a.look.text2)
						a.figures(fmt.Sprint(k.n), a.look.text).Style(stressed)
					})
				}
			})
		}
	})
}
