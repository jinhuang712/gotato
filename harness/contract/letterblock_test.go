package contract

import (
	"slices"
	"strings"
	"testing"
)

// What a path or a name holds is read back as it was, and it ends no block and
// starts no line.
func TestABlockIsReadBackAsWritten(t *testing.T) {
	paths := []string{"*.go", `a "b".md`, "a,b.md", "R&D/&lt;x", "a&copy.md", "<b>"}
	for _, body := range []string{"One line.", "Two\nlines."} {
		text := "Before.\n" + Block(RuleTag, body, Attr(RuleSlugAttr, "x"), Attr(RulePathAttr, `C:\w "x" & <y>&amp;`), ListAttr(RulePathsAttr, paths)) + "\nAfter."
		blocks, rest := ReadRuleBlocks(text)
		if len(blocks) != 1 || !slices.Equal(rest, []string{"Before.", "After."}) {
			t.Fatalf("%d blocks and the lines %q of\n%s", len(blocks), rest, text)
		}
		b := blocks[0]
		if b.Body != body || b.Attr(RuleSlugAttr) != "x" || b.Attr(RulePathAttr) != `C:\w "x" & <y>&amp;` || !slices.Equal(b.ListAttr(RulePathsAttr), paths) {
			t.Errorf("the block reads as %+v of\n%s", b, text)
		}
	}
}

func TestInlineStaysOnItsLineAndKeepsAPlainAmpersand(t *testing.T) {
	for text, want := range map[string]string{
		"/w/R&D/a b":       "/w/R&D/a b",
		"/w/a&copy":        "/w/a&amp;copy",
		"a\n</workspace>b": "a &lt;/workspace&gt;b",
		"a\u2028b\u2029c":  "a b c",
	} {
		if got := Inline(text); got != want || strings.ContainsAny(got, "\n<>") {
			t.Errorf("Inline(%q) = %q, want %q", text, got, want)
		}
	}
}
