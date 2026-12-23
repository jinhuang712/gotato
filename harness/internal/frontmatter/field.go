package frontmatter

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Field is one field at the top level of a document.
type Field struct {
	Name string
	// Line is the number of its first line in the file, from 1.
	Line int

	// value is what stands after the colon, without a comment, and with the
	// lines that go on with it.
	value scalar
	// below are the lines under a field that has its value there: a list, a
	// block of text, or fields of its own.
	below []string
	// next is the index of the line after the field.
	next int
}

// readFields reads the fields of the lines from the index start on.
func readFields(lines []string, start int) ([]Field, error) {
	var fields []Field
	for i := start; i < len(lines); {
		if isBlankOrComment(lines[i]) {
			i++
			continue
		}
		field, err := readField(lines, i)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(fields, func(f Field) bool { return f.Name == field.Name }) {
			return nil, fmt.Errorf("duplicate field %q at frontmatter line %d", field.Name, field.Line)
		}
		fields = append(fields, field)
		i = field.next
	}
	return fields, nil
}

func readField(lines []string, at int) (Field, error) {
	line := strings.TrimSpace(lines[at])
	if strings.HasPrefix(line, "-") {
		return Field{}, fmt.Errorf("list item outside a list at frontmatter line %d", at+1)
	}
	name, rest, ok := strings.Cut(line, ":")
	if !ok {
		return Field{}, fmt.Errorf("expected key: value at frontmatter line %d", at+1)
	}
	f := Field{Name: strings.TrimSpace(name), Line: at + 1, value: scan(strings.TrimSpace(rest)), next: at + 1}
	if f.value.text == "" || isBlockHeader(f.value.text) {
		f.takeBelow(lines, at)
		return f, nil
	}
	f.takeContinued(lines, at)
	return f, nil
}

// takeBelow takes the lines that stand deeper than the field, and the items of a
// list, which need not.
func (f *Field) takeBelow(lines []string, at int) {
	block := f.value.text != ""
	for i := at + 1; i < len(lines); i++ {
		switch {
		case strings.TrimSpace(lines[i]) == "" || !block && isBlankOrComment(lines[i]):
			continue
		case indentOf(lines[i]) <= indentOf(lines[at]) && (block || !strings.HasPrefix(strings.TrimSpace(lines[i]), "-")):
			f.below = lines[at+1 : f.next]
			return
		}
		f.next = i + 1
	}
	f.below = lines[at+1 : f.next]
}

// takeContinued takes the lines that go on with a text or a list that began on
// the line of the field. A line that reads as a field of its own is one, unless
// a quote or a bracket is open.
func (f *Field) takeContinued(lines []string, at int) {
	for i := at + 1; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if !f.value.open && (isBlankOrComment(line) || strings.HasPrefix(line, "-") || looksLikeField(line)) {
			return
		}
		if line != "" && indentOf(lines[i]) <= indentOf(lines[at]) {
			return
		}
		f.value, f.next = scan(strings.TrimSpace(f.value.text+" "+line)), i+1
	}
}

// looksLikeField reports whether a line begins with one word and a colon.
func looksLikeField(line string) bool {
	name, _, ok := strings.Cut(line, ":")
	name = strings.TrimSpace(name)
	return ok && name != "" && !strings.ContainsAny(name, " \t\"'")
}

func isBlankOrComment(line string) bool {
	line = strings.TrimSpace(line)
	return line == "" || strings.HasPrefix(line, "#")
}

func indentOf(line string) int { return len(line) - len(strings.TrimLeft(line, " \t")) }

// Text is the value of a field that holds a text: plain, in quotes, or a block.
func (f *Field) Text() (string, error) {
	if isBlockHeader(f.value.text) {
		return blockText(f.value.text, f.below), nil
	}
	if f.value.text != "" || len(f.below) == 0 {
		return f.value.unquoted()
	}
	first := slices.IndexFunc(f.below, func(line string) bool { return !isBlankOrComment(line) })
	line := strings.TrimSpace(f.below[first])
	if strings.HasPrefix(line, "-") || looksLikeField(line) {
		return "", fmt.Errorf("expected a text under frontmatter line %d", f.Line)
	}
	under := Field{Line: f.Line, value: scan(line)}
	under.takeContinued(append([]string{""}, f.below[first+1:]...), 0)
	return under.value.unquoted()
}

// List are the values of a field that holds a list, in brackets or with an item
// to a line. A field with no value is an error, since what it was meant to hold
// is not known.
func (f *Field) List() ([]string, error) {
	if f.value.text != "" {
		return f.value.items()
	}
	var out []string
	for _, item := range itemsIn(f.below) {
		if item.err != nil {
			return nil, fmt.Errorf("frontmatter line %d: %w", f.Line+item.after, item.err)
		}
		out = append(out, item.value)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("expected an item of a list under frontmatter line %d, or [] for none", f.Line)
	}
	return out, nil
}

// listItem is one item of a list, with the comments and blank lines over it.
type listItem struct {
	lines []string
	// after is how many lines after that of the field it stands.
	after int
	value string
	err   error
}

// itemsIn are the items of the lines under a field.
func itemsIn(below []string) []listItem {
	var items []listItem
	from := 0
	for i, line := range below {
		if isBlankOrComment(line) {
			continue
		}
		item := listItem{lines: below[from : i+1], after: i + 1}
		item.value, item.err = itemOf(strings.TrimSpace(line))
		items = append(items, item)
		from = i + 1
	}
	return items
}

func itemOf(line string) (string, error) {
	rest, ok := strings.CutPrefix(line, "-")
	if !ok || rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return "", fmt.Errorf("the item %q must begin with '- '", line)
	}
	value := scan(strings.TrimSpace(rest))
	if value.open {
		return "", errors.New("unterminated quote in " + value.text)
	}
	return value.unquoted()
}
