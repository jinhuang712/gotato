// Package frontmatter reads and changes the fields that a person writes between
// two fences before the text of a Markdown file, a small part of YAML. It knows
// the form alone: which fields there are, and what they mean, its callers say.
package frontmatter

import (
	"errors"
	"slices"
	"strings"
)

const (
	fence = "---"
	// byteOrderMark is what some editors write first in a file.
	byteOrderMark = "\uFEFF"
)

// Document is the text of a Markdown file. A change of a field leaves every
// other byte as it is: the mark, the line endings, the comments and the order.
type Document struct {
	mark string
	// front goes up to the closing fence, which is the first line of rest. A
	// file with no fields has no front, and all of it is rest. Each line has its
	// ending.
	front, rest []string
	// end is how the lines of the file end.
	end    string
	fields []Field
}

// New is a document with no field and no body.
func New() *Document {
	return &Document{end: "\n", front: []string{fence + "\n"}, rest: []string{fence + "\n"}}
}

// Parse reads the text of a file. A byte order mark and blank lines may come
// before the first fence, and a file whose first line of text is no fence has no
// fields.
func Parse(text string) (*Document, error) {
	d := &Document{}
	if rest, marked := strings.CutPrefix(text, byteOrderMark); marked {
		d.mark, text = byteOrderMark, rest
	}
	lines := strings.SplitAfter(text, "\n")
	d.rest, d.end = lines, lineEnding(lines[0])
	start := slices.IndexFunc(lines, func(line string) bool { return strings.TrimSpace(line) != "" })
	if start < 0 || !isFence(lines[start]) {
		return d, nil
	}
	length := slices.IndexFunc(lines[start+1:], isFence)
	// [CONTRACT] frontmatter that is never closed is an error, so no file loses its fields without a word.
	if length < 0 {
		return nil, errors.New("unclosed frontmatter")
	}
	end := start + 1 + length
	d.front, d.rest = slices.Clone(lines[:end]), lines[end:]
	var err error
	d.fields, err = readFields(d.front, start+1)
	return d, err
}

// Fields are the fields at the top level, in their order.
func (d *Document) Fields() []Field { return slices.Clone(d.fields) }

// Body is the text after the fields, without the blank lines that lead it.
func (d *Document) Body() string {
	rest := d.rest
	if d.front != nil {
		rest = rest[1:]
	}
	return strings.TrimLeft(strings.Join(rest, ""), "\r\n")
}

// Text is the document as it stands.
func (d *Document) Text() string {
	return d.mark + strings.Join(d.front, "") + strings.Join(d.rest, "")
}

func isFence(line string) bool { return strings.TrimSpace(line) == fence }

func lineEnding(line string) string {
	if strings.HasSuffix(line, "\r\n") {
		return "\r\n"
	}
	return "\n"
}
