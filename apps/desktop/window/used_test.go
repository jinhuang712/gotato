package window

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// A file is sorted by its ending, case ignored, with a few well-known names
// of source that have none.
func TestFileKindOf(t *testing.T) {
	for path, want := range map[string]*usedKind{
		"/w/report.pdf":         fileDocuments,
		"/w/Notes.MD":           fileDocuments,
		"/w/slides.pptx":        fileDocuments,
		"/w/plain.txt":          fileDocuments,
		"/w/book.xlsx":          fileSheets,
		"/w/data.CSV":           fileSheets,
		"/w/shot.PNG":           fileImages,
		"/w/photo.heic":         fileImages,
		"/w/main.go":            fileCode,
		"/w/config.yaml":        fileCode,
		"/w/pyproject.toml":     fileCode,
		"/w/index.html":         fileCode,
		"/w/site.css":           fileCode,
		"/w/package.json":       fileCode,
		"/w/Makefile":           fileCode,
		"/w/build/Dockerfile":   fileCode,
		"/w/.gitignore":         fileCode,
		"/w/LICENSE":            fileOther,
		"/w/archive.tar.gz":     fileOther,
		"/w/movie.mov":          fileOther,
		"/w/dir.with.dots/file": fileOther,
	} {
		if got := fileKindOf(path); got != want {
			t.Errorf("fileKindOf(%q) = %q, want %q", path, got.name, want.name)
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
		{"README", "/w/README", fileOther, ""}, {"d.png", "/w/d.png", fileImages, ""}, {"b.pdf", "/w/b.pdf", fileDocuments, ""}, {"a.go", "/w/a.go", fileCode, ""},
	}
	if !slices.Equal(got, want) {
		t.Errorf("the files read are %+v, want %+v", got, want)
	}
}

// The Extensions card holds the skills, the latest loaded first.
func TestUsedExtensions(t *testing.T) {
	got := usedExtensions(timeline.Ledger{Skills: []string{"go", "docs"}})
	if got.total != 2 || !slices.Equal(got.kinds, []usedCount{{usedSkills, 2}}) {
		t.Errorf("card = %+v", got)
	}
	if got.items[0].title != "docs" || got.items[1].title != "go" || got.items[0].detail != "Skill" {
		t.Errorf("items = %+v", got.items)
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
	if got.total != 4 {
		t.Errorf("total = %d", got.total)
	}
	if want := []usedCount{{usedPages, 2}, {usedSearches, 2}}; !slices.Equal(got.kinds, want) {
		t.Errorf("kinds = %+v, want %+v", got.kinds, want)
	}
	want := []usedItem{
		{"rust traits", "Search", usedSearches, ""},
		{"example.test:8080/a", "example.test:8080", usedPages, "http://example.test:8080/a"},
		{"Tutorial: Get started", "go.dev", usedPages, "https://go.dev/doc/tutorial?x=1"},
		{"go generics", "Search", usedSearches, ""},
	}
	if !slices.Equal(got.items, want) {
		t.Errorf("items = %+v, want %+v", got.items, want)
	}
}

// A kind with nothing in it is left out, and a card with no items has a total
// of nothing, so it is not shown.
func TestUsedCardsWithNothing(t *testing.T) {
	for name, card := range map[string]usedCard{
		"extensions": usedExtensions(timeline.Ledger{}), "sources": usedSources(timeline.Ledger{}),
	} {
		if card.total != 0 || len(card.kinds) != 0 || len(card.items) != 0 {
			t.Errorf("%s: %+v", name, card)
		}
	}
	if got := usedSources(timeline.Ledger{Sources: []timeline.Source{{Words: "x"}}}); len(got.kinds) != 1 || got.kinds[0].kind != usedSearches {
		t.Errorf("sources = %+v, want the searches alone", got.kinds)
	}
}
