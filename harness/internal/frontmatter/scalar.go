package frontmatter

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// scalar is a value on one line, without the comment after it.
type scalar struct {
	text string
	// commas are where the items of a list in brackets part.
	commas []int
	// open says that a quote or a bracket is not closed.
	open bool
}

// scan reads the value that begins text. A quote opens a quoted text only where
// an item begins, so that of a word like don't is a letter.
func scan(text string) scalar {
	s := scalar{text: text}
	list, begins := strings.HasPrefix(text, "["), true
	for i := len(text) - len(strings.TrimPrefix(text, "[")); i < len(text); i++ {
		switch ch := text[i]; {
		case isSpace(ch):
		case startsComment(text, i):
			return scan(strings.TrimSpace(text[:i]))
		case list && ch == ',':
			s.commas, begins = append(s.commas, i), true
		case begins && isQuote(ch):
			end, closed := closingQuote(text, i)
			if !closed {
				s.open = true
				return s
			}
			i, begins = end, false
		default:
			begins = false
		}
	}
	s.open = list && !strings.Contains(text, "]")
	return s
}

func isQuote(ch byte) bool { return ch == '"' || ch == '\'' }

// closingQuote is the index of the quote that closes the one at i.
func closingQuote(text string, i int) (end int, ok bool) {
	quote := text[i]
	for j := i + 1; j < len(text); j++ {
		switch {
		case quote == '"' && text[j] == '\\':
			j++
		case text[j] != quote:
		case quote == '\'' && j+1 < len(text) && text[j+1] == quote:
			j++
		default:
			return j, true
		}
	}
	return 0, false
}

func startsComment(text string, i int) bool {
	return text[i] == '#' && (i == 0 || isSpace(text[i-1]))
}

func isSpace(ch byte) bool { return ch == ' ' || ch == '\t' }

// unquoted is the text of s without the quotes around it.
func (s scalar) unquoted() (string, error) {
	switch {
	case strings.HasPrefix(s.text, `"`):
		text, err := strconv.Unquote(s.text)
		if err != nil {
			return "", fmt.Errorf("invalid double-quoted text %s", s.text)
		}
		return text, nil
	case strings.HasPrefix(s.text, "'"):
		if len(s.text) < len("''") || !strings.HasSuffix(s.text, "'") || s.open {
			return "", fmt.Errorf("unterminated single-quoted text %s", s.text)
		}
		return strings.ReplaceAll(s.text[1:len(s.text)-1], "''", "'"), nil
	}
	return s.text, nil
}

// items are the texts of a list in brackets.
func (s scalar) items() ([]string, error) {
	if !strings.HasPrefix(s.text, "[") || !strings.HasSuffix(s.text, "]") || s.open {
		return nil, fmt.Errorf("%s is not a list", s.text)
	}
	end := len(s.text) - 1
	if strings.TrimSpace(s.text[1:end]) == "" {
		return nil, nil
	}
	var out []string
	from := 1
	for _, to := range append(s.commas, end) {
		item := strings.TrimSpace(s.text[from:to])
		if item == "" {
			return nil, errors.New("empty item in a list")
		}
		text, err := scalar{text: item}.unquoted()
		if err != nil {
			return nil, err
		}
		out, from = append(out, text), to+1
	}
	return out, nil
}

// blockHeader is what stands after the colon of a block of text: literal or
// folded, and what becomes of the line breaks at its end.
var blockHeader = regexp.MustCompile(`^[|>][-+0-9]*$`)

func isBlockHeader(text string) bool { return blockHeader.MatchString(text) }

// blockText is a block of text with its indent taken off. The lines of a folded
// one are joined, with a line break for each blank line. The breaks at its end
// go, since a field of this kind is a name or a sentence.
func blockText(header string, lines []string) string {
	indent := -1
	for _, line := range lines {
		if strings.TrimSpace(line) != "" && (indent < 0 || indentOf(line) < indent) {
			indent = indentOf(line)
		}
	}
	var b strings.Builder
	for i, line := range lines {
		line = strings.TrimRight(line, "\r\n")
		line = line[min(max(indent, 0), len(line)):]
		switch folded := header[0] == '>'; {
		case !folded && i > 0, folded && line == "":
			b.WriteByte('\n')
		case folded && b.Len() > 0 && !strings.HasSuffix(b.String(), "\n"):
			b.WriteByte(' ')
		}
		b.WriteString(line)
	}
	return strings.TrimSpace(b.String())
}
