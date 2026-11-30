package window

import (
	"math"
	"slices"
	"strings"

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

// tableWidths keeps, for one reply, the widths its tables' columns would
// take unwrapped, measured once for each text the reply shows, and the
// reply's width they were last fitted to.
type tableWidths struct {
	text    string
	columns [][]float32
	width   float32
}

// tableWidthsKey keys a reply's tableWidths among its element's state.
type tableWidthsKey struct{}

// fitTables sets the widest a column of a table in the reply text may grow
// before its cells wrap, in whole ems, so that every table of the reply fits
// the reply's width in the last frame, and returns it. A reply with no table
// keeps the theme's. Until the reply has a width, and while it changes, it
// asks for one more frame, so the tables settle at the width the reply has.
func (a *App) fitTables(c *ui.Context, col ui.Element, text string, th *markdown.Theme) float32 {
	if !strings.Contains(text, "|") {
		return th.TableMaxColumn
	}
	kept := ui.Local(col, tableWidthsKey{}, func() tableWidths { return tableWidths{} })
	width := col.Bounds().W
	if width != kept.width {
		kept.width = width
		c.Invalidate()
	}
	if width <= 0 {
		return th.TableMaxColumn
	}
	if kept.text != text {
		kept.text, kept.columns = text, measureTables(c, text, th)
	}
	widest := th.TableMaxColumn * th.FontSize
	pad := 2*th.TableCellPadding[0]*th.FontSize + 1
	for _, columns := range kept.columns {
		room := width - tableFrame - pad*float32(len(columns))
		widest = min(widest, waterLevel(columns, room))
	}
	th.TableMaxColumn = max(float32(math.Floor(float64(widest/th.FontSize))), tableNarrowest)
	return th.TableMaxColumn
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
func measureTables(c *ui.Context, text string, th *markdown.Theme) [][]float32 {
	doc := parser.New(parser.Default)
	doc.Set(text)
	var out [][]float32
	for i := 0; i < doc.Len(); i++ {
		if b := doc.Block(i); b.Kind == parser.Table {
			out = append(out, measureTable(c, doc, i, th))
		}
	}
	return out
}

// measureTable is the width of each column's widest cell of the table at
// block i.
func measureTable(c *ui.Context, doc *parser.Document, i int, th *markdown.Theme) []float32 {
	widths := make([]float32, len(doc.Block(i).Align))
	for r := i + 1; r < doc.Block(i).Next; r = doc.Block(r).Next {
		weight := 0
		if doc.Block(r).Header {
			weight = th.StrongWeight
		}
		k := 0
		for cell := r + 1; cell < doc.Block(r).Next && k < len(widths); cell = doc.Block(cell).Next {
			w, _ := c.MeasureText(0, cellSpans(doc.Inlines(cell), th, weight)...)
			widths[k] = max(widths[k], w)
			k++
		}
	}
	return widths
}

// cellSpans are the spans a cell's text is measured with: its code in the
// code font, the rest in the body's.
func cellSpans(inlines []parser.Inline, th *markdown.Theme, weight int) []ui.Span {
	var spans []ui.Span
	for _, in := range inlines {
		switch in.Kind {
		case parser.Code:
			spans = append(spans, ui.Span{Text: in.Text, Font: th.CodeFont, Size: th.CodeSize * th.FontSize, Weight: weight})
		case parser.Text, parser.SoftBreak:
			text := in.Text
			if in.Kind == parser.SoftBreak {
				text = " "
			}
			spans = append(spans, ui.Span{Text: text, Font: th.Font, Size: th.FontSize, Weight: weight})
		}
	}
	return spans
}
