package window

import (
	"math"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// tableNarrowest is the narrowest, in ems, a column of a reply's table
// wraps to. A table whose columns cannot fit the reading column at this
// width keeps it and scrolls sideways inside the column.
const tableNarrowest = 6

// tableFrame is the width, in points, of a table's left and right border.
const tableFrame = 2

// fitTables returns what gives, for a size of the text, the widest a column of
// a table in a reply may grow before its cells wrap, in whole ems, so that
// every table of the reply fits the width col, the reply, has. whole gives the
// text of the reply once all of it arrived, and "" until then: a reply that
// streams keeps the theme's widest, as does one with no table or with no width
// yet, since a table that is fitted anew is made anew. A binding that calls it
// follows the text and the width. The columns are measured once for a text and
// a size.
func fitTables(col ui.Element, whole func() string, th *markdown.Theme) func(size float32) float32 {
	room := col.Size()
	var columns [][]float32
	var measured struct {
		text string
		size float32
	}
	return func(size float32) float32 {
		text := whole()
		if !strings.Contains(text, "|") {
			return th.TableMaxColumn
		}
		width := room.Get().Width
		if width <= 0 {
			return th.TableMaxColumn
		}
		theme := *th
		theme.FontSize = size
		if measured.text != text || measured.size != size {
			columns = measureTables(text, &theme)
			measured.text, measured.size = text, size
		}
		return fitColumns(columns, width, &theme)
	}
}

// fitColumns is the widest, in whole ems, a column of the tables whose
// columns are measured in columns may grow so that each table fits width.
func fitColumns(columns [][]float32, width float32, th *markdown.Theme) float32 {
	widest := th.TableMaxColumn * th.FontSize
	pad := 2*th.TableCellPadding[0]*th.FontSize + 1
	for _, table := range columns {
		room := width - tableFrame - pad*float32(len(table))
		widest = min(widest, waterLevel(table, room))
	}
	return max(float32(math.Floor(float64(widest/th.FontSize))), tableNarrowest)
}

// waterLevel is the widest a column may grow so that columns, each as wide
// as its text up to that width, take no more than room together.
func waterLevel(columns []float32, room float32) float32 {
	sorted := slices.Sorted(slices.Values(columns))
	for i, w := range sorted {
		left := float32(len(sorted) - i)
		if w*left > room {
			return room / left
		}
		room -= w
	}
	return math.MaxFloat32
}

// measureTables is, for each table of text, the width of each of its
// columns' widest cell, unwrapped.
func measureTables(text string, th *markdown.Theme) [][]float32 {
	doc := parser.New(parser.Default)
	doc.Set(text)
	var out [][]float32
	for i := range doc.Len() {
		if b := doc.Block(i); b.Kind == parser.Table {
			out = append(out, measureTable(doc, i, th))
		}
	}
	return out
}

// measureTable is the width of each column's widest cell of the table at
// block i.
func measureTable(doc *parser.Document, i int, th *markdown.Theme) []float32 {
	widths := make([]float32, len(doc.Block(i).Align))
	for r := i + 1; r < doc.Block(i).Next; r = doc.Block(r).Next {
		var weight s.Weight
		if doc.Block(r).Header {
			weight = th.StrongWeight
		}
		k := 0
		for cell := r + 1; cell < doc.Block(r).Next && k < len(widths); cell = doc.Block(cell).Next {
			w := ui.ShapeRichText(cellSpans(doc.Inlines(cell), th, weight), s.Attr{}, 0).Width
			widths[k] = max(widths[k], w)
			k++
		}
	}
	return widths
}

// cellSpans are the spans a cell's text is measured with: its code in the
// code font, the rest in the body's, what is bold in its weight and all else in
// plain.
func cellSpans(inlines []parser.Inline, th *markdown.Theme, plain s.Weight) []ui.Span {
	var spans []ui.Span
	// bold is where the last bold part ends.
	bold := 0
	for i, in := range inlines {
		weight := plain
		if i < bold {
			weight = th.StrongWeight
		}
		switch in.Kind {
		case parser.Strong:
			bold = max(bold, in.Next)
		case parser.Code:
			spans = append(spans, ui.Span{Text: in.Text, Style: s.Of(s.Font(th.CodeFont), s.FontSize(th.CodeSize*th.FontSize), s.FontWeight(weight))})
		case parser.Text, parser.SoftBreak:
			text := in.Text
			if in.Kind == parser.SoftBreak {
				text = " "
			}
			spans = append(spans, ui.Span{Text: text, Style: s.Of(s.Font(th.Font), s.FontSize(th.FontSize), s.FontWeight(weight))})
		}
	}
	return spans
}
