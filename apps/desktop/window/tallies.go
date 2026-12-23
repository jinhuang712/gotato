package window

import (
	"fmt"
	"math"
	"strconv"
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

// tallyWidth is the width of the title of a card and its tallies in one line,
// with wide the width of a text in it.
func tallyWidth(title string, tallies []tally, wide func(string) float32) float32 {
	all := wide(title)
	for _, t := range tallies {
		all += kindApart + iconSize + kindGap + wide(strconv.Itoa(t.n))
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

// textWidth is the width of a text in the size of a card's text, up to the next
// whole point.
func textWidth(text string, size float32) float32 {
	return float32(math.Ceil(float64(ui.ShapeText(text, s.Of(s.FontSize(size), s.FontFeatures("tnum")), 0).Width)))
}
