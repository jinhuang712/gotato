package cli

import (
	"maps"
	"strings"
)

// output is what an operation prints: in the JSON manual and in the text one.
type output struct {
	shape map[string]any
	text  string
}

// object is one JSON object with the fields named; one that ends in "?" can be
// missing.
func object(fields string) output {
	names, optional := fieldsOf(fields)
	shape := map[string]any{"fields": names}
	if len(optional) > 0 {
		shape["optional"] = optional
	}
	return output{shape: shape, text: "JSON " + fields}
}

// fieldsOrOK is an object with the fields when the operation reads, and
// {"ok":true} when it changes something.
func fieldsOrOK(fields string) output {
	names, _ := fieldsOf(fields)
	return output{
		shape: map[string]any{"read_fields": names, "write_fields": []string{"ok"}},
		text:  "JSON " + fields + " on read, ok on write",
	}
}

// ok is the answer of a change that has nothing else to say.
func ok() output { return object("ok") }

func fieldsOf(fields string) (names, optional []string) {
	for field := range strings.FieldsSeq(fields) {
		name, missing := strings.CutSuffix(field, "?")
		names = append(names, name)
		if missing {
			optional = append(optional, name)
		}
	}
	return names, optional
}

// stdout is the output as the JSON manual shows it.
func (o output) stdout() map[string]any {
	shape := map[string]any{"default": "json", "type": "object", "selectors": []string{}}
	maps.Copy(shape, o.shape)
	return shape
}
