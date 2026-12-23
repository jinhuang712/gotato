package frontmatter

import (
	"strings"
	"testing"
)

func TestAChangeLeavesTheRestAsItIs(t *testing.T) {
	const text = "---\r\n# why\r\na: >\r\n  long\r\n  text\r\nb: 1 # note\r\n---\r\n\r\nBody.\r\n"
	d := parsed(t, text)
	d.Set("a", "short")
	d.Set("b", "2")
	d.Set("c", "3")
	d.SetBody("New\nbody.")
	if want := "---\r\n# why\r\na: short\r\nb: 2 # note\r\nc: 3\r\n---\r\n\r\nNew\r\nbody.\r\n"; d.Text() != want {
		t.Errorf("the document is\n%q\nwant\n%q", d.Text(), want)
	}
	d = parsed(t, text)
	d.Remove("a")
	if want := strings.Replace(text, "a: >\r\n  long\r\n  text\r\n", "", 1); d.Text() != want {
		t.Errorf("without the field the document is\n%q\nwant\n%q", d.Text(), want)
	}
	d = New()
	d.SetList("l", []string{"a", "b"})
	d.SetBody("Text.")
	if want := "---\nl:\n  - \"a\"\n  - \"b\"\n---\nText.\n"; d.Text() != want {
		t.Errorf("a new document is %q, want %q", d.Text(), want)
	}
}
