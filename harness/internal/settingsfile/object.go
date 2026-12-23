package settingsfile

import (
	"bytes"
	"encoding/json/jsontext"
	"slices"
)

// object is where a JSON object and its members are in a text.
type object struct {
	// ok is false when the value there is no object.
	ok bool
	// start is the opening brace, and end the byte after the closing one.
	start, end int
	members    []member
}

// member is where a member of an object is: its name begins at start, and its
// value goes from value to end.
type member struct {
	name              string
	start, value, end int
}

// objectAt finds the object that begins at at, after white space at most. The
// text parses, so no token of it fails.
func objectAt(text []byte, at int) object {
	dec := jsontext.NewDecoder(bytes.NewReader(text[at:]), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	open, err := dec.ReadToken()
	if err != nil || open.Kind() != jsontext.KindBeginObject {
		return object{}
	}
	offset := func() int { return at + int(dec.InputOffset()) }
	obj := object{ok: true, start: offset() - 1}
	for dec.PeekKind() == jsontext.KindString {
		quoted, err := dec.ReadValue()
		if err != nil {
			return object{}
		}
		m := member{start: offset() - len(quoted)}
		name, _ := jsontext.AppendUnquote(nil, quoted)
		m.name = string(name)
		value, err := dec.ReadValue()
		if err != nil {
			return object{}
		}
		m.value, m.end = offset()-len(value), offset()
		obj.members = append(obj.members, m)
	}
	_, _ = dec.ReadToken()
	obj.end = offset()
	return obj
}

// last is the member of a name, the last one when the name is there twice, as
// a reader of the file takes it.
func (o object) last(name string) (member, bool) {
	for _, m := range slices.Backward(o.members) {
		if m.name == name {
			return m, true
		}
	}
	return member{}, false
}

// span is what goes with member i: its comma, and the white space between it
// and its neighbor.
func (o object) span(i int) (from, to int) {
	switch {
	case i > 0:
		return o.members[i-1].end, o.members[i].end
	case len(o.members) > 1:
		return o.members[0].start, o.members[1].start
	}
	return o.start + 1, o.end - 1
}
