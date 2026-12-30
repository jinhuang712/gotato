package window

import (
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// This file is the text of a line on the page, how it wraps, and what a copy of it
// holds.

// indentMost is the most of a row that the indent of a line takes where it wraps, in
// percent: a narrow column has to leave room for the words.
const indentMost = 40

// codePart is what a text of the list is: of the left column or the right one, and the
// indent of a line or its words.
type codePart struct{ left, indent bool }

// indentOf is the space a line starts with, and "" for a line of nothing else.
func indentOf(line string) string {
	words := strings.TrimLeftFunc(line, unicode.IsSpace)
	if words == "" {
		return ""
	}
	return line[:len(line)-len(words)]
}

// withoutStart leaves out the first bytes of the runs of a line.
func withoutStart(spans []ui.Span, bytes int) []ui.Span {
	for i, span := range spans {
		if bytes < len(span.Text) {
			span.Text = span.Text[bytes:]
			return append([]ui.Span{span}, spans[i+1:]...)
		}
		bytes -= len(span.Text)
	}
	return nil
}

// code builds the text of a line in the colors of its language. The rest of a line that
// wraps goes on under its first word.
func (l *codeList) code(path string, line codeLine, left bool) {
	look := s.Of(sourceFont, s.LineHeight(float32(codePitch)/sizeCode), s.TextColor(colors.text))
	indent := ""
	if l.wraps {
		indent = indentOf(line.text)
	}
	if indent != "" {
		l.holds(ui.Text(indent).Style(look, s.NoShrink(true), s.Width(indentWidth(indent)), s.MaxWidth(s.Percent(indentMost)), s.Overflow(s.Clip)), codePart{left, true})
	}
	words := ui.Spans(func() []ui.Span { return withoutStart(l.spans(path, line), len(indent)) }).Style(look)
	l.holds(words, codePart{left: left})
	if l.wraps {
		words.Style(s.SingleLine(false), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Margin(0, codeEnd, 0, 0))
		return
	}
	words.Style(s.NoShrink(true))
}

// indentWidth is the room of an indent. A text of nothing but space has none of its own.
func indentWidth(indent string) float32 {
	return float32(columnsIn(indent)) * ui.ShapeText("0", sourceFont, 0).Width
}

// wrappedTall is about how high a line is in a room so wide.
func wrappedTall(line string, room float32) float32 {
	if float32(columnsIn(line))*ui.ShapeText("0", sourceFont, 0).Width <= room {
		return codePitch
	}
	indent := indentOf(line)
	room -= min(indentWidth(indent), room*indentMost/percent)
	return codePitch * float32(len(ui.ShapeText(line[len(indent):], s.Of(sourceFont, s.SingleLine(false)), max(1, room)).Lines))
}

// holds keeps what a text of the list is while it is there, for a copy of it.
func (l *codeList) holds(text ui.Element, of codePart) {
	l.parts[text] = of
	ui.OnCleanup(func() { delete(l.parts, text) })
}

// copied is what a copy of the selection holds: the lines as they are in the file, and
// of two columns those of the one that the selection starts in.
func (l *codeList) copied(chosen []ui.SelectedText) transfer.Data {
	// [DATA-LOSS] only the rows in view are there to be selected, and Select All means the file.
	if l.allOf(chosen) {
		return transfer.TextData(l.wholeText())
	}
	var out strings.Builder
	column, started, indented := codePart{}, false, false
	for _, part := range chosen {
		of, code := l.parts[part.Element]
		if code && !started {
			column.left = of.left
		}
		if code && of.left != column.left {
			continue
		}
		if started && !indented {
			out.WriteByte('\n')
		}
		out.WriteString(string([]rune(part.Text)[part.Start:part.End]))
		started, indented = true, of.indent
	}
	return transfer.TextData(out.String())
}

// allOf reports whether a selection holds every line there is on the page.
func (l *codeList) allOf(chosen []ui.SelectedText) bool {
	held := 0
	for _, part := range chosen {
		if _, code := l.parts[part.Element]; code {
			held++
		}
	}
	if held == 0 || held < len(l.parts) {
		return false
	}
	last := chosen[len(chosen)-1]
	return chosen[0].Start == 0 && last.End == len([]rune(last.Text))
}

// wholeText is the text of every line the list has, of two columns the right one.
func (l *codeList) wholeText() string {
	var out strings.Builder
	for _, r := range ui.Untrack(l.rows) {
		if r.line.there() {
			out.WriteString(r.line.text + "\n")
		}
	}
	return strings.TrimSuffix(out.String(), "\n")
}
