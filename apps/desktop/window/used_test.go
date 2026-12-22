package window

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// A file is sorted by its ending, case ignored, with a few well-known names
// of source that have none.
func TestFileKindOf(t *testing.T) {
	for path, want := range map[string]string{
		"/w/report.pdf":         "Documents",
		"/w/Notes.MD":           "Documents",
		"/w/slides.pptx":        "Documents",
		"/w/plain.txt":          "Documents",
		"/w/book.xlsx":          "Spreadsheets",
		"/w/data.CSV":           "Spreadsheets",
		"/w/shot.PNG":           "Images",
		"/w/photo.heic":         "Images",
		"/w/main.go":            "Code",
		"/w/config.yaml":        "Code",
		"/w/pyproject.toml":     "Code",
		"/w/index.html":         "Code",
		"/w/site.css":           "Code",
		"/w/package.json":       "Code",
		"/w/Makefile":           "Code",
		"/w/build/Dockerfile":   "Code",
		"/w/.gitignore":         "Code",
		"/w/LICENSE":            "Other",
		"/w/archive.tar.gz":     "Other",
		"/w/movie.mov":          "Other",
		"/w/dir.with.dots/file": "Other",
	} {
		if got := fileKindOf(path); got != want {
			t.Errorf("fileKindOf(%q) = %q, want %q", path, got, want)
		}
	}
}

// The files a conversation read stand latest first, each with its kind, and
// without one it changed too.
func TestReadFiles(t *testing.T) {
	got := readFiles(timeline.Ledger{
		Read:    []string{"/w/a.go", "/w/b.pdf", "/w/c.go", "/w/d.png", "/w/README"},
		Changed: []timeline.FileChange{{Path: "/w/c.go", Added: 1}, {Path: "/w/new.go", Created: true}},
	})
	want := []usedItem{
		{"README", "/w/README", "Other", ""}, {"d.png", "/w/d.png", "Images", ""}, {"b.pdf", "/w/b.pdf", "Documents", ""}, {"a.go", "/w/a.go", "Code", ""},
	}
	if !slices.Equal(got, want) {
		t.Errorf("the files read are %+v, want %+v", got, want)
	}
}

// The Extensions card holds the skills, the latest loaded first.
func TestUsedExtensions(t *testing.T) {
	got := usedExtensions(timeline.Ledger{Skills: []string{"go", "docs"}})
	if got.Total != 2 || !slices.Equal(got.Kinds, []usedKind{{"Skills", 2}}) {
		t.Errorf("card = %+v", got)
	}
	if got.Items[0].Title != "docs" || got.Items[1].Title != "go" || got.Items[0].Detail != "Skills" {
		t.Errorf("items = %+v", got.Items)
	}
}

// The Sources card shows a page by its address without the scheme over its
// host, and a search by its words over "Search", the latest first whatever the
// kind.
func TestUsedSources(t *testing.T) {
	got := usedSources(timeline.Ledger{Sources: []timeline.Source{
		{Words: "go generics"},
		{Address: "https://go.dev/doc/tutorial?x=1", Title: "Tutorial: Get started"},
		{Address: "http://example.test:8080/a"},
		{Words: "rust traits"},
	}})
	if got.Total != 4 {
		t.Errorf("total = %d", got.Total)
	}
	if want := []usedKind{{"Web pages", 2}, {"Searches", 2}}; !slices.Equal(got.Kinds, want) {
		t.Errorf("kinds = %+v, want %+v", got.Kinds, want)
	}
	want := []usedItem{
		{"rust traits", "Search", "Searches", ""},
		{"example.test:8080/a", "example.test:8080", "Web pages", "http://example.test:8080/a"},
		{"Tutorial: Get started", "go.dev", "Web pages", "https://go.dev/doc/tutorial?x=1"},
		{"go generics", "Search", "Searches", ""},
	}
	if !slices.Equal(got.Items, want) {
		t.Errorf("items = %+v, want %+v", got.Items, want)
	}
}

// A kind with nothing in it is left out, and a card with no items has a total
// of nothing, so it is not shown.
func TestUsedCardsWithNothing(t *testing.T) {
	for name, card := range map[string]usedCard{
		"extensions": usedExtensions(timeline.Ledger{}), "sources": usedSources(timeline.Ledger{}),
	} {
		if card.Total != 0 || len(card.Kinds) != 0 || len(card.Items) != 0 {
			t.Errorf("%s: %+v", name, card)
		}
	}
	if got := usedSources(timeline.Ledger{Sources: []timeline.Source{{Words: "x"}}}); len(got.Kinds) != 1 || got.Kinds[0].Name != "Searches" {
		t.Errorf("sources = %+v, want the searches alone", got.Kinds)
	}
}
