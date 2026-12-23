package window

import (
	"slices"
	"strings"
	"unicode"
)

const (
	// outputTab is the columns between two tab stops of a task's output.
	outputTab = 8
	// outputLine is the most runes of one line. A longer one goes on in the next.
	outputLine = 2000
	// wideRune is the first rune that may take two columns.
	wideRune = 0x1100
	// escape and bell are the bytes that begin and may end a control sequence.
	escape = '\x1b'
	bell   = '\a'
)

// outputRow is one line of a task's output. no counts on from the first line
// that was read, so it names the line as earlier ones are dropped, and columns
// is about how wide the line is, in characters.
type outputRow struct {
	no      int
	text    string
	columns int
}

// escaping is where a text stands in a control sequence of a terminal.
type escaping int

const (
	escNone escaping = iota
	// escBegan is after ESC, and escShort in a sequence that one more letter ends.
	escBegan
	escShort
	// escCursor is in a sequence of parameters, as of a color or a move.
	escCursor
	// escText is in a sequence that holds a text, as the window's title, and
	// escTextEnds after an ESC in it.
	escText
	escTextEnds
)

// plainOutput turns what a task writes into lines with no control sequence,
// piece by piece as it comes. A line that a carriage return begins anew holds
// only its last state. It keeps the last lines, about keep bytes of them.
type plainOutput struct {
	keep int
	rows []outputRow
	// size is the bytes of rows, and next the number of the line under way.
	size, next int
	line       []rune
	// anew says a carriage return came, so the next character begins the line
	// again, and params holds those of an escCursor.
	anew   bool
	esc    escaping
	params []rune
	// cut says there was more before the first line, and ragged that the first
	// line may have lost its start.
	cut, ragged bool
}

// restart drops every line. What comes next goes on after a gap.
func (p *plainOutput) restart() {
	*p = plainOutput{keep: p.keep, next: p.next + 1}
}

// write takes the next piece of the output.
func (p *plainOutput) write(text string) {
	for _, r := range text {
		if p.esc == escNone || !p.escaped(r) {
			p.take(r)
		}
	}
	p.trim()
}

// trim drops the first lines past what is kept.
func (p *plainOutput) trim() {
	drop := 0
	for p.size > p.keep && drop < len(p.rows)-1 {
		p.size -= len(p.rows[drop].text) + 1
		drop++
	}
	if drop > 0 {
		p.rows, p.cut, p.ragged = p.rows[drop:], true, false
	}
}

// escaped takes a character of a control sequence, and reports false when the
// character ends the sequence and is part of the output itself.
func (p *plainOutput) escaped(r rune) bool {
	// [LIVENESS] a sequence that never ends hides the rest of its line, and not of the output.
	if r == '\n' {
		p.esc = escNone
		return false
	}
	switch p.esc {
	case escBegan:
		p.began(r)
	case escShort:
		if r < ' ' || r > '/' {
			p.esc = escNone
		}
	case escCursor:
		p.cursor(r)
	case escText:
		p.inText(r)
	case escTextEnds:
		p.esc = escNone
		if r != '\\' {
			p.began(r)
		}
	}
	return true
}

// began takes the character after ESC, which says what kind of sequence it is.
func (p *plainOutput) began(r rune) {
	switch {
	case r == '[':
		p.esc, p.params = escCursor, p.params[:0]
	case strings.ContainsRune("]PX^_", r):
		p.esc = escText
	case r >= ' ' && r <= '/':
		p.esc = escShort
	case r != escape:
		p.esc = escNone
	}
}

// inText takes a character of the text a sequence holds.
func (p *plainOutput) inText(r rune) {
	switch r {
	case bell:
		p.esc = escNone
	case escape:
		p.esc = escTextEnds
	}
}

// cursor takes a character of an escCursor. Of all it may ask, only to erase
// the line is done.
func (p *plainOutput) cursor(r rune) {
	if r < '@' || r > '~' {
		p.params = append(p.params, r)
		return
	}
	p.esc = escNone
	if r == 'K' && (p.anew || string(p.params) == "2") {
		p.line = p.line[:0]
	}
}

// take takes a character that belongs to no sequence.
func (p *plainOutput) take(r rune) {
	switch {
	case r == '\n':
		p.endLine()
	case r == '\r':
		p.anew = true
	case r == escape:
		p.esc = escBegan
	case r == '\b':
		p.line = p.line[:max(0, len(p.line)-1)]
	case r == '\t':
		at := columnsOf(p.line)
		if p.anew {
			at = 0
		}
		for range outputTab - at%outputTab {
			p.put(' ')
		}
	case !unicode.IsControl(r):
		p.put(r)
	}
}

// put adds a character to the line under way.
func (p *plainOutput) put(r rune) {
	if p.anew {
		p.line, p.anew = p.line[:0], false
	}
	if len(p.line) == outputLine {
		p.endLine()
	}
	p.line = append(p.line, r)
}

// endLine ends the line under way.
func (p *plainOutput) endLine() {
	row := p.underWay()
	p.rows = append(p.rows, row)
	p.size += len(row.text) + 1
	p.next++
	p.line, p.anew = p.line[:0], false
}

// underWay is the line under way as a row.
func (p *plainOutput) underWay() outputRow {
	return outputRow{no: p.next, text: string(p.line), columns: columnsOf(p.line)}
}

// columnsOf is about how many columns a line takes.
func columnsOf(line []rune) int {
	columns := len(line)
	for _, r := range line {
		if r >= wideRune {
			columns++
		}
	}
	return columns
}

// shown is the lines as they stand, the one under way too once it has text. A
// first line that lost its start is left out when there are others.
func (p *plainOutput) shown() []outputRow {
	rows := slices.Clone(p.rows)
	if len(p.line) > 0 {
		rows = append(rows, p.underWay())
	}
	if p.ragged && len(rows) > 1 {
		return rows[1:]
	}
	return rows
}

// latestLine is the last line that is not blank, trimmed, or "".
func latestLine(rows []outputRow) string {
	for _, row := range slices.Backward(rows) {
		if text := strings.TrimSpace(row.text); text != "" {
			return text
		}
	}
	return ""
}
