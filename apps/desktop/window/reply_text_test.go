package window

import (
	"strings"
	"testing"
)

func TestPlainTextOfABlock(t *testing.T) {
	for name, c := range map[string]struct{ md, want string }{
		"code as written": {
			"Run:\n\n```py\n# setup\ndef __init__(self, **kw): pass\n```\n",
			"Run:\n\n# setup\ndef __init__(self, **kw): pass",
		},
		"a code span as written": {"Set `__name__` and ``a`b``.", "Set __name__ and a`b."},
		"names with underscores": {"see snake_case_name and a__b__c", "see snake_case_name and a__b__c"},
		"a nested list":          {"- one\n- **two**\n  1. in\n  2. on\n- [x] done", "- one\n- two\n  1. in\n  2. on\n- [x] done"},
		"a list with paragraphs": {"1. one\n\n   more\n\n2. two", "1. one\n\n   more\n\n2. two"},
		"code in a list":         {"- run\n  ```\n  a\n    b\n  ```\n- end", "- run\n  a\n    b\n- end"},
		"a list below its line":  {"All done:\n- see `a.go`", "All done:\n- see a.go"},
		"a table":                {"| a | b |\n|---|---|\n| 1 | **2** |\n\nend", "a\tb\n1\t2\n\nend"},
		"line breaks":            {"soft\nbreak  \nhard", "soft\nbreak\nhard"},
		"a link and a picture":   {"[the docs](https://x.y) ![alt](p.png)", "the docs alt"},
		"nothing":                {" \n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := plainText(c.md); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// BenchmarkOneLine reads the line of a card for each piece of a long reply
// that streams.
func BenchmarkOneLine(b *testing.B) {
	piece := "## Part\n\nSee **this** and [the docs](https://x.y) in `go.mod`.\n\n- one\n- two\n\n```go\nfunc f() {}\n```\n\n"
	for name, reply := range map[string]string{
		"start": piece,
		"long":  strings.Repeat(piece, 500),
	} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				oneLine(reply)
			}
		})
	}
}
