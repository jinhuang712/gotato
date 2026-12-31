package window

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// This file is what stands in the place of a file while it is read: a sketch of what
// comes, where it will stand. Most files show before their sketch does.

// The look of a sketch, in points and in shares of the ink of the text.
const (
	// waitBar is the height of a piece that stands for a line of text, waitNumber the
	// width of one for its number, and waitRound the radius of their corners.
	waitBar    = 8
	waitNumber = 11
	waitRound  = 3
	// waitInk is the ink of a piece, and waitLight what the light that passes adds.
	waitInk   = 0.055
	waitLight = 0.065
	// waitFades is how much of its ink the sketch has lost at its foot: how long the
	// file is, is not known.
	waitFades = 0.75
)

// The light goes down the window once in a waitPeriod, over waitReach points, and is
// waitBand points tall on each side of its middle.
const (
	waitPeriod = 2600 * time.Millisecond
	waitReach  = 1100
	waitBand   = 240
)

// How many lines of code stand for the changes of a file that is compared, alone and
// among others.
const (
	waitLinesAlone  = 14
	waitLinesAmong  = 3
	waitLettersLine = 4
)

// waitPiece is a piece of a sketch, from the top left of its room.
type waitPiece struct {
	x, y, width, height float32
	// ink is its share of the ink of a line of text.
	ink float32
}

// waitCode are the lines of code that a sketch shows, over and over: how far each is
// indented and how long it is, in letters. One with no letters is empty.
var waitCode = [][2]int{
	{0, 15}, {0, 0}, {0, 34}, {0, 27}, {1, 22}, {1, 41}, {2, 30}, {2, 12}, {1, 1}, {1, 26}, {0, 1}, {0, 0},
	{0, 46}, {0, 31}, {1, 18}, {1, 37}, {1, 52}, {2, 24}, {1, 1}, {1, 14}, {0, 1}, {0, 0},
}

// waitText are the lines of a page of text, over and over: how much of its width each
// takes, how tall it is and the room over it.
var waitText = []struct{ width, height, over float32 }{
	{0.38, 18, 34}, {0.96, waitBar, 26}, {0.91, waitBar, 16}, {0.55, waitBar, 16},
	{0.27, 13, 34}, {0.93, waitBar, 22}, {0.98, waitBar, 16}, {0.88, waitBar, 16}, {0.34, waitBar, 16},
	{0.31, 13, 34}, {0.97, waitBar, 22}, {0.62, waitBar, 16},
}

// textPieces sketch a page of text at x and y, down to end.
func textPieces(x, y, width, end float32) []waitPiece {
	var out []waitPiece
	y -= waitText[0].over
	for i := 0; ; i++ {
		line := waitText[i%len(waitText)]
		if y += line.over; y+line.height > end {
			return out
		}
		out = append(out, waitPiece{x, y, width * line.width, line.height, 1})
		y += line.height
	}
}

// sheetPieces sketch a sheet of paper with text on it.
func sheetPieces(sheet ui.Rect) []waitPiece {
	const margin = 0.12
	edge := sheet.W * margin
	return append([]waitPiece{{sheet.X, sheet.Y, sheet.W, sheet.H, 0.5}}, textPieces(sheet.X+edge, sheet.Y+edge, sheet.W-2*edge, sheet.Y+sheet.H-edge)...)
}

// codeColumn is where a column of code starts, how far it goes, and how wide the numbers
// before it are.
type codeColumn struct {
	x, end  float32
	numbers []float32
}

// pieces sketch the n-th line of code of the column at y.
func (c codeColumn) pieces(n int, y float32) []waitPiece {
	var out []waitPiece
	x, top := c.x, y+(codePitch-waitBar)/2.0
	for _, wide := range c.numbers {
		x += wide
		out = append(out, waitPiece{x - waitNumber, top, waitNumber, waitBar, 0.6})
	}
	x += codeSign
	line, letter := waitCode[n%len(waitCode)], ui.ShapeText("0", sourceFont, 0).Width
	x += float32(line[0]*waitLettersLine) * letter
	if width := min(float32(line[1])*letter, c.end-codeEnd-x); width > 0 {
		out = append(out, waitPiece{x, top, width, waitBar, 1})
	}
	return out
}

// leastNumbers is how wide a column of numbers is at least.
func leastNumbers() float32 { return guttersOf([]deskRow{{after: 1}}).after }

// sketchOf is the sketch of a file of the kind in a room of a size.
func sketchOf(kind fileKind, room ui.Size) []waitPiece {
	width, height := room.Width-2*inspectionPad, room.Height-2*inspectionPad
	switch kind {
	case fileMarkdown:
		column := min(room.Width, columnWidth)
		return textPieces((room.Width-column)/2+inspectionPad, inspectionGap, column-2*inspectionPad, room.Height)
	case filePDF:
		width = min(width, paperMost)
		return sheetPieces(ui.Rect{X: (room.Width - width) / 2, Y: inspectionPad, W: width, H: width * math.Sqrt2})
	case fileOutside:
		width = min(width, height/math.Sqrt2)
		return sheetPieces(ui.Rect{X: (room.Width - width) / 2, Y: (room.Height - width*math.Sqrt2) / 2, W: width, H: width * math.Sqrt2})
	case filePicture:
		const across, down = 3, 2
		width = min(width, columnWidth, height*across/down)
		tall := width * down / across
		return []waitPiece{{(room.Width - width) / 2, (room.Height - tall) / 2, width, tall, 1}}
	}
	var out []waitPiece
	column := codeColumn{end: room.Width, numbers: []float32{leastNumbers()}}
	for n := 0; float32(codeHead+(n+1)*codePitch) < room.Height; n++ {
		out = append(out, column.pieces(n, float32(codeHead+n*codePitch))...)
	}
	return out
}

// afterWait shows what says that something is read once that takes a while.
func afterWait() *ui.Animated {
	shown := ui.NewAnimated(0, ui.Animation{Duration: fadeTime, Delay: nameWait, NonMotion: true})
	shown.Set(1)
	return shown
}

// lightAt is how much of the light that passes is at a height of the window, from 0 to 1.
func lightAt(y float32, now time.Time) float64 {
	turn := float64(now.Sub(now.Truncate(waitPeriod))) / float64(waitPeriod)
	middle := turn*(waitReach+2*waitBand) - waitBand
	return 1 - ease(math.Abs(float64(y)-middle), 0, waitBand)
}

// sketched has a box paint a sketch, which words name for a screen reader. fades says
// how much of its ink is gone at the foot of the box.
func sketched(box ui.Element, words string, fades float32, pieces func(room ui.Size) []waitPiece) {
	shown := afterWait()
	if words != "" {
		box.Role(ui.RoleStatus).Label(words)
	}
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		if shown.Peek() == 0 || r.Intersect(p.Visible()).Empty() {
			return
		}
		ink := p.Theme().Resolve(colors.text)
		for _, piece := range pieces(ui.Size{Width: r.W, Height: r.H}) {
			strong := float32(waitInk)
			if !p.ReduceMotion() {
				strong += waitLight * float32(lightAt(r.Y+piece.y, p.Now()))
			}
			strong *= piece.ink * shown.Peek() * (1 - fades*min(1, piece.y/r.H))
			p.Fill(ui.Rect{X: r.X + piece.x, Y: r.Y + piece.y, W: piece.width, H: piece.height}, ink.Alpha(strong), waitRound)
		}
		if !p.ReduceMotion() {
			nextFrame(p, glideFrame)
		}
	})
	repaints(box, shown)
}

// waiting sketches the file while it is read.
func (v *fileView) waiting() {
	kind := v.kind
	if kind == fileMarkdown && ui.Untrack(v.source.Get) {
		kind = fileText
	}
	box := ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center))
	sketched(box, "Opening "+v.name, waitFades, func(room ui.Size) []waitPiece { return sketchOf(kind, room) })
}

// waitRow sketches a line of the changes of a file while they are worked out.
func (l *codeList) waitRow(r deskRow) {
	numbers := []float32{leastNumbers()}
	if !l.pairs {
		numbers = append(numbers, numbers[0])
	}
	// The sketch of the changes fades to its last line as that of a file does to its foot.
	left := 1 - waitFades*float32(r.n)/waitLinesAlone
	sketched(ui.Box().Style(s.Width(s.Fill), s.Height(codePitch)), r.words, 0, func(room ui.Size) []waitPiece {
		columns := []codeColumn{{end: room.Width, numbers: numbers}}
		if l.pairs {
			half := room.Width / 2
			columns = []codeColumn{{end: half, numbers: numbers}, {x: half, end: room.Width, numbers: numbers}}
		}
		var out []waitPiece
		for _, column := range columns {
			for _, piece := range column.pieces(r.n, 0) {
				piece.ink *= left
				out = append(out, piece)
			}
		}
		return out
	})
}

// waitRows are the rows of a file whose changes are being worked out, the first of which
// says so.
func waitRows(path string, count int) []deskRow {
	rows := make([]deskRow, count)
	for i := range rows {
		rows[i] = deskRow{kind: deskWait, path: path, n: i}
	}
	rows[0].words = "Comparing"
	return rows
}
