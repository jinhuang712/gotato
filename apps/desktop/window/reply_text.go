package window

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui/markdown/parser"
)

// replyText is the words the toolkit draws of a reply, which the find field
// looks in, even for replies outside the virtual list. A line parts
// neighboring paragraphs and table cells.
func replyText(source string) string {
	var text strings.Builder
	eachText(source, func(_ string, words blockWords) {
		text.WriteString(words.lines)
		if !words.verbatim {
			text.WriteString(parser.PlainText(words.inlines))
			text.WriteByte('\n')
		}
	})
	return text.String()
}

// plainText is the text of a reply without the marks of its Markdown: what
// the person reads, as Copy puts it on the clipboard. Lists keep their marks,
// code stands as it was written, and a tab parts the cells of a table.
func plainText(source string) string {
	var text strings.Builder
	eachText(source, func(lead string, words blockWords) {
		text.WriteString(lead)
		indent := lead[strings.LastIndexByte(lead, '\n')+1:]
		below := "\n" + strings.Repeat(" ", len(indent))
		text.WriteString(strings.ReplaceAll(words.text(), "\n", below))
	})
	return strings.TrimSpace(text.String())
}

// taskMarks are the boxes of the items of a list of tasks.
var taskMarks = map[parser.Task]string{parser.Unchecked: "[ ] ", parser.Checked: "[x] "}

// blockWords is the words of one block: the lines of code as they were
// written, or the inlines of a paragraph or a heading.
type blockWords struct {
	verbatim, heading bool
	lines             string
	inlines           []parser.Inline
}

// text is the words with the line breaks as they were written: a recap has a
// title on a line of its own, which a space would run into the text.
func (w blockWords) text() string {
	if w.verbatim {
		return strings.TrimSuffix(w.lines, "\n")
	}
	var text strings.Builder
	from := 0
	for i, inline := range w.inlines {
		if inline.Kind == parser.LineBreak || inline.Kind == parser.SoftBreak {
			text.WriteString(parser.PlainText(w.inlines[from:i]))
			text.WriteByte('\n')
			from = i + 1
		}
	}
	text.WriteString(parser.PlainText(w.inlines[from:]))
	return text.String()
}

// eachText walks the words a reply draws, block by block. The lead is what
// stands before them: what parts them from the block above, and the marks and
// the indent of the lists that hold them.
func eachText(source string, each func(lead string, words blockWords)) {
	doc := parser.Parse(source)
	above := 0
	for i := 1; i < doc.Len(); i++ {
		words := blockWords{}
		switch kind := doc.Block(i).Kind; kind {
		case parser.Paragraph, parser.Heading, parser.TableCell:
			words.heading, words.inlines = kind == parser.Heading, doc.Inlines(i)
		case parser.CodeBlock, parser.HTMLBlock, parser.MathBlock:
			words.verbatim, words.lines = true, doc.Lines(i)
		default:
			continue
		}
		each(blockGap(doc, source, above, i)+listMarks(doc, above, i), words)
		above = i
	}
}

// blockGap is what parts a block from the one with words above it: a blank
// line where the source has one, and a tab between the cells of a row.
func blockGap(doc *parser.Document, source string, above, at int) string {
	if above == 0 {
		return ""
	}
	last, block := doc.Block(above), doc.Block(at)
	if last.Kind == parser.TableCell && block.Kind == parser.TableCell {
		if last.Parent == block.Parent {
			return "\t"
		}
		return "\n"
	}
	if strings.Count(source[last.End:block.Start], "\n") > 1 {
		return "\n\n"
	}
	return "\n"
}

// listMarks is the mark of each list item that begins with the block, and
// spaces as wide for each that began above it.
func listMarks(doc *parser.Document, above, at int) string {
	marks := ""
	for i := doc.Block(at).Parent; i > 0; i = doc.Block(i).Parent {
		item := doc.Block(i)
		if item.Kind != parser.Item {
			continue
		}
		mark := itemMark(doc.Block(item.Parent), item)
		if i < above {
			mark = strings.Repeat(" ", len(mark))
		} else {
			mark += taskMarks[item.Task]
		}
		marks = mark + marks
	}
	return marks
}

// itemMark is the mark of a list item with the space after it.
func itemMark(list, item *parser.Block) string {
	mark := string(list.Marker) + " "
	if list.Ordered {
		mark = strconv.Itoa(item.Number) + mark
	}
	return mark
}
