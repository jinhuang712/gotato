package window

import (
	"strings"

	"github.com/egoist/mygo/ui/syntax"
)

// This file reads a text as the lines that a page draws.

// sourceLine is a line of a text, by its number from 1, with the state in which
// the coloring of its language comes to it.
type sourceLine struct {
	no    int
	state uint64
	text  string
}

// linesIn are the lines of a text, each with the state in which the coloring of its
// language comes to it.
func linesIn(text string, lang *syntax.Language) []sourceLine {
	var out []sourceLine
	var state uint64
	var tokens []syntax.Token
	for line := range strings.Lines(text) {
		words, _ := splitEnding(line)
		words = cutLine(words)
		out = append(out, sourceLine{no: len(out) + 1, state: state, text: words})
		if lang != nil {
			tokens, state = lang.Tokenizer.Tokenize(words, state, tokens[:0])
		}
	}
	return out
}

// cutLine is a line as far as it shows.
//
// [LIVENESS] a file may be one line of a megabyte, which takes seconds to lay out.
func cutLine(line string) string {
	if len(line) <= outputLine {
		return line
	}
	letters := []rune(line)
	if len(letters) <= outputLine {
		return line
	}
	return string(letters[:outputLine]) + "…"
}
