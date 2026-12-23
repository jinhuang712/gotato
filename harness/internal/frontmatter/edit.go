package frontmatter

import (
	"slices"
	"strconv"
	"strings"
)

// Quote is text as a value in quotes.
func Quote(text string) string { return strconv.Quote(text) }

// itemLead stands before an item of a list that the document has no item of yet.
const itemLead = "  - "

// SetBody puts body after the fields and the blank lines that follow them.
func (d *Document) SetBody(body string) {
	at := 0
	if d.front != nil {
		d.rest[0] = strings.TrimRight(d.rest[0], "\r\n") + d.end
		at = 1
	}
	for at < len(d.rest) && strings.TrimRight(d.rest[at], "\r\n") == "" {
		at++
	}
	d.rest = d.rest[:at:at]
	if body != "" {
		d.rest = append(d.rest, strings.ReplaceAll(body, "\n", d.end)+d.end)
	}
}

// Set writes value, as it stands in the file, as the value of the field name,
// and keeps the comment after it. A field that is not there gets a line of its
// own at the end.
func (d *Document) Set(name, value string) {
	f, ok := d.field(name)
	if !ok {
		d.add(name + ": " + value)
		return
	}
	d.replace(f, d.header(f, value))
}

// SetList writes values as the list of the field name. The items that stay keep
// their lines and the comments over them, and a list in brackets stays one.
func (d *Document) SetList(name string, values []string) {
	quoted := make([]string, len(values))
	for i, value := range values {
		quoted[i] = Quote(value)
	}
	f, ok := d.field(name)
	switch {
	case !ok:
		lines := []string{name + ":"}
		for _, value := range quoted {
			lines = append(lines, itemLead+value)
		}
		d.add(lines...)
	case f.value.text != "":
		d.Set(name, "["+strings.Join(quoted, ", ")+"]")
	default:
		d.replace(f, append([]string{d.front[f.Line-1]}, d.itemLines(itemsIn(f.below), values)...)...)
	}
}

// itemLines are the lines of a list of values, those of old where they are of
// the same value.
func (d *Document) itemLines(old []listItem, values []string) []string {
	lead := itemLead
	if len(old) > 0 {
		first := old[0].lines[len(old[0].lines)-1]
		lead = first[:indentOf(first)] + "- "
	}
	old = slices.Clone(old)
	var lines []string
	for _, value := range values {
		i := slices.IndexFunc(old, func(item listItem) bool { return item.err == nil && item.value == value })
		if i < 0 {
			lines = append(lines, lead+Quote(value)+d.end)
			continue
		}
		lines = append(lines, old[i].lines...)
		old = slices.Delete(old, i, i+1)
	}
	return lines
}

// Remove takes the field name out, if it is there.
func (d *Document) Remove(name string) {
	if f, ok := d.field(name); ok {
		d.replace(f)
	}
}

func (d *Document) field(name string) (Field, bool) {
	i := slices.IndexFunc(d.fields, func(f Field) bool { return f.Name == name })
	if i < 0 {
		return Field{}, false
	}
	return d.fields[i], true
}

// header is the first line of f with value in the place of its own.
func (d *Document) header(f Field, value string) string {
	name, rest, _ := strings.Cut(d.front[f.Line-1], ":")
	if old := scan(strings.TrimSpace(rest)).text; old != "" {
		return name + ":" + strings.Replace(rest, old, value, 1)
	}
	return name + ": " + value + strings.TrimRight(rest, "\r\n") + d.end
}

// add puts lines at the end of the fields. A file with none gets its fences.
func (d *Document) add(lines ...string) {
	if d.front == nil {
		d.front = []string{fence + d.end}
		d.rest = append([]string{fence + d.end, d.end}, d.rest...)
	}
	for _, line := range lines {
		d.front = append(d.front, line+d.end)
	}
	d.reread()
}

// replace puts lines in the place of those of f.
func (d *Document) replace(f Field, lines ...string) {
	d.front = slices.Replace(d.front, f.Line-1, f.next, lines...)
	d.reread()
}

// reread finds the fields again after a change of the lines.
func (d *Document) reread() {
	start := slices.IndexFunc(d.front, isFence)
	// The lines were read before the change, which writes only what can be read.
	d.fields, _ = readFields(d.front, start+1)
}
