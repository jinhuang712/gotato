package window

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/syntax"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// This file draws what an unfolded call returned at the verbose level, as a
// code editor shows a file, its code in the one ink of the replies' code
// blocks.

// editorLines is the most lines of a result an unfolded call shows at the
// verbose level.
const editorLines = 8

// editorView is a result as editorBlock shows it: the call's whole target,
// the numbers of the lines shown and the lines, and how many lines follow.
type editorView struct {
	header, numbers string
	lines           []string
	lang            *syntax.Language
	more            int
}

// editorViewOf is what editorBlock shows of a call t that returned out. The
// lines of a file read are numbered from the first line read, others from 1.
func editorViewOf(t *timeline.ToolCall, out string) editorView {
	view := editorView{header: fullTarget(t), lines: []string{"No output"}}
	if out == "" {
		return view
	}
	// Only a read returns the file itself; an edit returns a sentence.
	if t.ToolID == contract.ToolRead {
		view.lang = syntax.LanguageFor(t.Summary)
	}
	lines := strings.Split(out, "\n")
	view.more = max(len(lines)-editorLines, 0)
	lines = lines[:len(lines)-view.more]
	first := 1
	if from, _, ok := strings.Cut(t.Metadata[contract.MetaLines], "-"); ok {
		first = max(atoiOr(from, 1), 1)
	}
	numbers := make([]string, len(lines))
	for i := range lines {
		numbers[i] = strconv.Itoa(first + i)
	}
	view.numbers, view.lines = strings.Join(numbers, "\n"), lines
	return view
}

// atoiOr is the number s writes, or or when it writes none.
func atoiOr(s string, or int) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return or
}

// editorBlock builds what a call returned as a code editor shows a file:
// the call's whole target over a hairline, then the first editorLines lines
// of the result after their numbers, and a quiet line that counts the rest.
func (a *App) editorBlock(cv *conversation, it *timeline.Item) {
	view := func() editorView {
		cv.state()
		return editorViewOf(it.Tool, toolOutput(it))
	}
	edge := s.Of(s.Radius(radiusPanel), s.BorderWidth(1), s.BorderColor(a.look.line2))
	// The block starts under the recap, after the icon of the line.
	ui.Box().Style(s.Width(s.Fill), s.Padding(gapTight, 0, gapLoose, toolIconSize+gapLoose)).Children(func() {
		a.editorFrame(view, edge)
	})
}

// editorFrame builds the frame of editorBlock with its header, numbered
// lines and count of the lines that follow.
func (a *App) editorFrame(view func() editorView, edge s.Attr) {
	code := s.Of(s.Font("monospace"), s.FontSize(sizeCaption), s.LineHeight(lineHeight))
	ui.Column().Style(s.Width(s.Fill), edge).Children(func() {
		ui.Show(func() bool { return view().header != "" }, func() {
			ui.Text(func() string { return view().header }).Selectable().Style(code, s.TextColor(a.look.text2), s.Padding(gapTight, gapLoose))
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(a.look.line2))
		})
		ui.Row().Style(s.Padding(gapTight, gapLoose), s.Gap(gapLoose)).Children(func() {
			ui.Text(func() string { return view().numbers }).Style(code, s.TextColor(a.look.muted), s.TextAlign(s.End), s.NoShrink(true))
			ui.Spans(func() []ui.Span {
				v := view()
				return codeSpans(v.lines, v.lang, a.codeColors())
			}).Selectable().Style(code, s.TextColor(a.look.text), s.Shrink(1), s.MinWidth(0))
		})
		ui.Show(func() bool { return view().more > 0 }, func() {
			ui.Text(func() string { return fmt.Sprintf("%d more lines", view().more) }).
				Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.Padding(0, gapLoose, gapTight, gapLoose))
		})
	})
}

// codeSpans are lines as runs of text in colors: each token of lang in the
// color colors give its kind, and every line in the text color with no lang.
func codeSpans(lines []string, lang *syntax.Language, colors *markdown.CodeColors) []ui.Span {
	var out []ui.Span
	var state uint64
	var tokens []syntax.Token
	for i, line := range lines {
		if i > 0 {
			out = append(out, ui.Span{Text: "\n"})
		}
		if lang == nil {
			out = append(out, ui.Span{Text: line})
			continue
		}
		tokens, state = lang.Tokenizer.Tokenize(line, state, tokens[:0])
		out = append(out, tokenSpans(line, tokens, colors)...)
	}
	return out
}

// tokenSpans are the runs of line, one for each of its tokens, in the color
// colors give the token's kind, and the rest of the line after them.
func tokenSpans(line string, tokens []syntax.Token, colors *markdown.CodeColors) []ui.Span {
	var out []ui.Span
	start := 0
	for _, token := range tokens {
		look := colors.Tokens[token.Kind]
		attr := s.TextColor(look.Color)
		if look.Bold {
			attr = s.Of(attr, s.FontWeight(s.Weight(weightBold)))
		}
		out = append(out, ui.Span{Text: line[start:token.End], Style: attr})
		start = token.End
	}
	if start < len(line) {
		out = append(out, ui.Span{Text: line[start:]})
	}
	return out
}
