package settingsfile

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// defaultIndent is one level of a file that has no members to take it from.
const defaultIndent = "  "

// Document is the text of a file that holds one JSON object. A change of a
// member leaves every other byte as it is: the order, the spacing, the escapes
// and the keys nobody reads.
type Document struct{ text []byte }

// Parse reads the text of a file; blank text is an object with no members.
func Parse(text []byte) (*Document, error) {
	if len(bytes.TrimSpace(text)) == 0 {
		return &Document{text: []byte("{}\n")}, nil
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(text, &members); err != nil {
		return nil, err
	}
	if members == nil {
		return nil, errNull
	}
	return &Document{text: slices.Clone(text)}, nil
}

// Text is the document as it stands.
func (d *Document) Text() []byte { return slices.Clone(d.text) }

// Get is the value at path, a key and then a key of the object it holds, or
// nil when there is none.
func (d *Document) Get(path ...string) json.RawMessage {
	at, end := 0, len(d.text)
	for _, name := range path {
		m, ok := objectAt(d.text, at).last(name)
		if !ok {
			return nil
		}
		at, end = m.value, m.end
	}
	return slices.Clone(json.RawMessage(d.text[at:end]))
}

// Decode reads the value at path into into, the whole document with no path, and
// reports whether there is one. A value of another form is an error that names
// the path.
func (d *Document) Decode(into any, path ...string) (found bool, err error) {
	raw := d.Get(path...)
	if raw == nil {
		return false, nil
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return true, &shapeError{fmt.Sprintf("%s does not parse: %v", cmp.Or(strings.Join(path, "."), "the whole"), err)}
	}
	return true, nil
}

// Set puts value at path. Objects on the way are made where they are missing
// or null, and one that holds something else is an error.
func (d *Document) Set(value any, path ...string) error {
	at := 0
	for i, name := range path {
		obj := objectAt(d.text, at)
		if !obj.ok {
			return &shapeError{strings.Join(path[:i], ".") + " is not an object"}
		}
		m, found := obj.last(name)
		rest := path[i+1:]
		switch {
		case !found:
			return d.insert(obj, name, nested(value, rest))
		case len(rest) == 0 || string(d.text[m.value:m.end]) == "null":
			return d.replace(obj, m, nested(value, rest))
		}
		at = m.value
	}
	return nil
}

// Delete takes the member at path away, if it is there.
func (d *Document) Delete(path ...string) {
	parents, name := path[:len(path)-1], path[len(path)-1]
	at := 0
	for _, parent := range parents {
		m, ok := objectAt(d.text, at).last(parent)
		if !ok {
			return
		}
		at = m.value
	}
	for {
		obj := objectAt(d.text, at)
		i := slices.IndexFunc(obj.members, func(m member) bool { return m.name == name })
		if i < 0 {
			return
		}
		from, to := obj.span(i)
		d.text = slices.Delete(d.text, from, to)
	}
}

// nested is value inside an object for each key of path.
func nested(value any, path []string) any {
	for _, name := range slices.Backward(path) {
		value = map[string]any{name: value}
	}
	return value
}

// replace puts value in the place of that of m, a member of obj.
func (d *Document) replace(obj object, m member, value any) error {
	raw, err := encode(value, lineIndent(d.text, m.start), d.indentIn(obj))
	if err != nil {
		return err
	}
	d.text = slices.Replace(d.text, m.value, m.end, raw...)
	return nil
}

// insert adds a member after the last of obj, laid out like it.
func (d *Document) insert(obj object, name string, value any) error {
	unit := d.indentIn(obj)
	indent := lineIndent(d.text, obj.start) + unit
	at, before, after := obj.start+1, "\n"+indent, "\n"+lineIndent(d.text, obj.start)
	if n := len(obj.members); n > 0 {
		indent = lineIndent(d.text, obj.members[n-1].start)
		at, before, after = obj.members[n-1].end, ",\n"+indent, ""
		if unit == "" {
			before = ", "
		}
	}
	key, err := encode(name, "", "")
	if err != nil {
		return err
	}
	raw, err := encode(value, indent, unit)
	if err != nil {
		return err
	}
	end := at
	if len(obj.members) == 0 {
		end = obj.end - 1
	}
	d.text = slices.Replace(d.text, at, end, slices.Concat([]byte(before), key, []byte(": "), raw, []byte(after))...)
	return nil
}

// indentIn is one level of indentation of what is written in obj, as the file
// has it, or "" when obj has its members on one line.
func (d *Document) indentIn(obj object) string {
	if len(obj.members) > 0 && !bytes.ContainsRune(d.text[obj.start:obj.members[0].start], '\n') {
		return ""
	}
	if top := objectAt(d.text, 0); len(top.members) > 0 {
		if unit := lineIndent(d.text, top.members[0].start); unit != "" {
			return unit
		}
	}
	return defaultIndent
}

// lineIndent is the white space that begins the line of the byte at.
func lineIndent(text []byte, at int) string {
	line := text[bytes.LastIndexByte(text[:at], '\n')+1 : at]
	return string(line[:len(line)-len(bytes.TrimLeft(line, " \t"))])
}

// encode is value as JSON after prefix, with indent for each level, or on one
// line when indent is empty.
func encode(value any, prefix, indent string) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if indent != "" {
		enc.SetIndent(prefix, indent)
	}
	if err := enc.Encode(value); err != nil {
		return nil, fmt.Errorf("encode: %w", err)
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}
