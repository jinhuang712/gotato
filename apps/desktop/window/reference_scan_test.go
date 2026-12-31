package window

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// referred is what a text refers to: the name each reference shows, and the file
// under dir with its line, or the address, that it goes to.
func referred(k known, dir, text string) []string {
	refs := k.references(text)
	var out []string
	for i, name := range shownNames(refs) {
		out = append(out, name+" > "+strings.TrimPrefix(refs[i].place(""), dir+"/"))
	}
	return out
}

func TestReferencesOfAMessage(t *testing.T) {
	dir := referenceFolder(t, "README.md", "docs/README.md", "window/chip.go", "cmd/chip.go", "cmd/main.go", "site/index.html", "my_file_name.go", "报告.html", "a b.md", "Makefile")
	other := referenceFolder(t, "shot.png", "pasted-1.png", "docs/notes.txt")
	k := known{
		folder: dir, paths: []string{filepath.Join(dir, "docs/README.md"), filepath.Join(dir, "cmd/main.go")},
		files: []contract.Attachment{
			{Label: "Image #1", Path: filepath.Join(other, "shot.png")},
			{Label: "Image #2", Path: filepath.Join(other, "pasted-1.png")},
			{Label: "File #3", Path: filepath.Join(other, "docs/notes.txt")},
		},
	}
	for name, c := range map[string]struct {
		text string
		want []string
	}{
		"a path with a line":          {"See window/chip.go:12.", []string{"chip.go" + chipGlue + lineMark + "12 > window/chip.go, line 12"}},
		"a line as GitHub says it":    {"See window/chip.go#L12-L20.", []string{"chip.go" + chipGlue + lineMark + "12" + lineTo + "20 > window/chip.go, lines 12–20"}},
		"several lines":               {"See window/chip.go:12-20.", []string{"chip.go" + chipGlue + lineMark + "12" + lineTo + "20 > window/chip.go, lines 12–20"}},
		"lines with a long dash":      {"见window/chip.go:12–20。", []string{"chip.go" + chipGlue + lineMark + "12" + lineTo + "20 > window/chip.go, lines 12–20"}},
		"lines that go backwards":     {"See window/chip.go:12-5.", []string{"chip.go" + chipGlue + lineMark + "12 > window/chip.go, line 12"}},
		"a line before the first":     {"See window/chip.go:0.", []string{"chip.go > window/chip.go"}},
		"lines from before the first": {"See window/chip.go:0-5.", []string{"chip.go > window/chip.go"}},
		"a link to several lines":     {"[chip.go](window/chip.go#L12-L20)", []string{"chip.go" + chipGlue + lineMark + "12" + lineTo + "20 > window/chip.go, lines 12–20"}},
		"a line and a column":         {"See window/chip.go:12:5.", []string{"chip.go" + chipGlue + lineMark + "12 > window/chip.go, line 12"}},
		"a path as code":              {"See `./window/chip.go:7`.", []string{"chip.go" + chipGlue + lineMark + "7 > window/chip.go, line 7"}},
		"a name with no ending":       {"Run `Makefile` now.", []string{"Makefile > Makefile"}},
		"a name in the folder":        {"Open my_file_name.go", []string{"my_file_name.go > my_file_name.go"}},
		"a file a tool opened":        {"main.go is done", []string{"main.go > cmd/main.go"}},
		"one name of two files":       {"README.md", nil},
		"two files of one name":       {"window/chip.go and cmd/chip.go", []string{"window/chip.go > window/chip.go", "cmd/chip.go > cmd/chip.go"}},
		"no such file":                {"and/or window/nope.go, e.g. v1.2.3", nil},
		"a part of a longer name":     {"window/chip.go-old", nil},
		"words around in Chinese":     {"请看window/chip.go文件，再打开“报告.html”。", []string{"chip.go > window/chip.go", "报告.html > 报告.html"}},
		"code that is fenced":         {"```\nwindow/chip.go [Image #1]\n```\n\n    window/chip.go\n", nil},
		"files handed over":           {"[Image #1]和[Image #2]，[File #3]；[Image #9]", []string{"shot.png > " + filepath.Join(other, "shot.png"), "Image 2 > " + filepath.Join(other, "pasted-1.png"), "notes.txt > " + filepath.Join(other, "docs/notes.txt")}},
		"an address":                  {"见https://example.com/a?x=1。然后", []string{"https://example.com/a?x=1 > https://example.com/a?x=1"}},
		"a link that says a thing":    {"[the **page**](site/index.html#L3)", []string{"the page > site/index.html, line 3"}},
		"a link that says its path":   {"[`site/index.html:3`](site/index.html:3)", []string{"index.html" + chipGlue + lineMark + "3 > site/index.html, line 3"}},
		"a link with an escape":       {"[notes](a%20b.md)", []string{"notes > a b.md"}},
		"a link to a missing file":    {"[plan](docs/plan.md)", []string{"plan > docs/plan.md"}},
		"a link to the web":           {"[guide](https://example.com/g)", []string{"guide > https://example.com/g"}},
		"in bold and in a table":      {"**window/chip.go**\n\n| a | b |\n|---|---|\n| cmd/main.go | x |\n", []string{"chip.go > window/chip.go", "main.go > cmd/main.go"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := referred(k, dir, c.text); !slices.Equal(got, c.want) {
				t.Errorf("%q refers to %q, want %q", c.text, got, c.want)
			}
		})
	}
}
