package frontmatter

import (
	"slices"
	"strings"
	"testing"
)

func parsed(t *testing.T, text string) *Document {
	t.Helper()
	d, err := Parse(text)
	if err != nil {
		t.Fatalf("Parse(%q): %v", text, err)
	}
	if d.Text() != text {
		t.Fatalf("the document of %q is %q", text, d.Text())
	}
	return d
}

// A field under another is that one's, and not one of the document.
func TestOnlyTheTopLevelHasFields(t *testing.T) {
	d := parsed(t, "\uFEFF\n---\nname: a\nmetadata:\n  name: other\n  list:\n    - x\nlicense: MIT\n---\n\nBody.\n")
	var names []string
	for _, f := range d.Fields() {
		names = append(names, f.Name)
	}
	if !slices.Equal(names, []string{"name", "metadata", "license"}) || d.Body() != "Body.\n" {
		t.Errorf("fields %q and the body %q", names, d.Body())
	}
	if line := d.Fields()[2].Line; line != 8 {
		t.Errorf("the last field is on line %d, want 8", line)
	}
}

func TestAFormThatCannotBeReadIsAnError(t *testing.T) {
	for text, want := range map[string]string{
		"---\na: 1\nbody":          "unclosed frontmatter",
		"---\na: 1\na: 2\n---\n":   "line 3",
		"\n---\na: 1\n- x\n---\n":  "line 4",
		"---\nno colon\n---\nbody": "line 2",
	} {
		if _, err := Parse(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Parse(%q) = %v, want an error with %q", text, err, want)
		}
	}
	for _, text := range []string{"", "text\n---\na: 1\n", "\uFEFF"} {
		if d := parsed(t, text); len(d.Fields()) != 0 {
			t.Errorf("%q has fields", text)
		}
	}
}
