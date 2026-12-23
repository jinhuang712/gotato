package frontmatter

import (
	"slices"
	"testing"
)

// textOf is the text of the first field of a document that holds one field.
func textOf(t *testing.T, front string) (string, error) {
	t.Helper()
	d := parsed(t, "---\n"+front+"\n---\nbody\n")
	if len(d.Fields()) != 1 {
		t.Fatalf("%q has the fields %+v, want one", front, d.Fields())
	}
	return d.Fields()[0].Text()
}

func TestATextIsReadInEveryFormOfIt(t *testing.T) {
	for front, want := range map[string]string{
		"d: plain":                              "plain",
		"d: Use when: it is so":                 "Use when: it is so",
		"d: don't # a note":                     "don't",
		"d: a#b":                                "a#b",
		"d: \"a \\\"b\\\" # c\" # a note":       `a "b" # c`,
		"d: 'it''s # so' # a note":              "it's # so",
		"d: [Beta] a thing":                     "[Beta] a thing",
		"d: >-\n  Folded\n  text.\n\n  More.":   "Folded text.\nMore.",
		"d: >\n  Folded text.":                  "Folded text.",
		"d: |\n  Two\n    lines.":               "Two\n  lines.",
		"d: |-\n  # no comment\n  x: y":         "# no comment\nx: y",
		"d: goes on\n  in a second line":        "goes on in a second line",
		"d: \"goes on\n  in: a second # line\"": "goes on in: a second # line",
		"d:\n  # a note\n  under it\n  twice":   "under it twice",
		"d:":                                    "",
		"d: # a note":                           "",
	} {
		if got, err := textOf(t, front); err != nil || got != want {
			t.Errorf("%q reads as %q, %v, want %q", front, got, err, want)
		}
	}
	for _, front := range []string{`d: "open`, "d: 'open", `d: "a" b`, "d:\n  - x", "d:\n  a: b"} {
		if got, err := textOf(t, front); err == nil {
			t.Errorf("%q reads as %q, want an error", front, got)
		}
	}
}

func TestAListIsReadInBothForms(t *testing.T) {
	for front, want := range map[string][]string{
		"l: []":                                 nil,
		"l: [a, 'b, c', \"d\"] # a note":        {"a", "b, c", "d"},
		"l: [it's, b's]":                        {"it's", "b's"},
		"l: [a,\n  b]":                          {"a", "b"},
		"l:\n- a\n# note\n\n- 'b' # note":       {"a", "b"},
		"l: # note\n  - it's # note\n  - \"b\"": {"it's", "b"},
	} {
		d := parsed(t, "---\n"+front+"\nafter: x\n---\n")
		got, err := d.Fields()[0].List()
		if err != nil || !slices.Equal(got, want) || len(d.Fields()) != 2 {
			t.Errorf("%q reads as %q, %v, with %d fields, want %q", front, got, err, len(d.Fields()), want)
		}
	}
	for _, front := range []string{"l:", "l: a", "l: [a", "l: [a,,b]", "l: [\"a]", "l:\n  a: b", "l:\n  -a", "l:\n  - \"a"} {
		if got, err := parsed(t, "---\n"+front+"\n---\n").Fields()[0].List(); err == nil {
			t.Errorf("%q reads as the list %q, want an error", front, got)
		}
	}
}
