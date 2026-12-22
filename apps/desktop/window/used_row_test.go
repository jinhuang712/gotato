package window

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

// A click on a file does what a click on a changed file does: an image is
// opened, and any other file is shown in Finder, since opening a script or an
// app would run it. It is no click on the card.
func TestAClickOnAUsedFile(t *testing.T) {
	r := usedRig(t, cardFiles)
	for _, label := range []string{"costs.csv, spreadsheets", "shot.png, images"} {
		if err := r.tt.Click(label); err != nil {
			t.Fatalf("%v: %q", err, r.tt.Texts())
		}
		settle(r.tt)
	}
	if want := []string{"/Users/sam/dev/gotato/data/costs.csv"}; !slices.Equal(r.revealed, want) {
		t.Errorf("shown in Finder: %q, want %q", r.revealed, want)
	}
	if want := []string{"/Users/sam/dev/gotato/docs/shot.png"}; !slices.Equal(r.opened, want) {
		t.Errorf("opened: %q, want %q", r.opened, want)
	}
	if r.shows("Documents 3, Spreadsheets 2, Images 1, Code 2, Other 6") {
		t.Error("the details opened")
	}
}

// The menu of a file offers its path and Finder, and then what the card's own
// menu does.
func TestTheMenuOfAUsedFile(t *testing.T) {
	r := usedRig(t, cardFiles)
	if err := r.tt.RightClick("costs.csv, spreadsheets"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if !r.shows("Copy path") || !r.shows("Reveal in Finder") || !r.shows("Medium") || !r.shows("Move over the composer") {
		t.Fatalf("the menu offers %q", r.tt.Texts())
	}
	if err := r.tt.Click("Copy path"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if got, want := r.tt.Clipboard(), "/Users/sam/dev/gotato/data/costs.csv"; got != want {
		t.Errorf("the clipboard holds %q, want %q", got, want)
	}
	r.app.cfg.Reveal = nil
	if err := r.tt.RightClick("cards.go, code"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if r.shows("Reveal in Finder") || !r.shows("Copy path") {
		t.Errorf("a window that cannot show a file offers %q", r.tt.Texts())
	}
}

// A skill takes no click and no ground under the pointer, and its menu copies
// its name.
func TestASkillTakesNoClick(t *testing.T) {
	r := usedRig(t, cardExtensions)
	row := r.mustFind("invoice-check, skills")
	before := r.groundOf("invoice-check, skills")
	r.tt.MoveTo(row.Center())
	r.tt.Frame()
	if after := r.groundOf("invoice-check, skills"); after != before {
		t.Errorf("the pointer on a skill changed its ground from %v to %v", before, after)
	}
	if err := r.tt.Click("invoice-check, skills"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if len(r.opened)+len(r.revealed)+len(r.tt.OpenedURLs()) != 0 || r.shows("Skills 4") {
		t.Errorf("a click on a skill opened %q %q %q, and the details show: %v", r.opened, r.revealed, r.tt.OpenedURLs(), r.shows("Skills 4"))
	}
	if err := r.tt.RightClick("invoice-check, skills"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if !r.shows("Copy name") || !r.shows("Medium") {
		t.Fatalf("the menu of a skill offers %q", r.tt.Texts())
	}
	if err := r.tt.Click("Copy name"); err != nil {
		t.Fatal(err)
	}
	if got := r.tt.Clipboard(); got != "invoice-check" {
		t.Errorf("the clipboard holds %q", got)
	}
}

// A click on a web page opens its address in the browser, if it is http or
// https, and on a search does nothing. A page has Open in browser and Copy
// address in its menu, and a search Copy.
func TestAClickOnASource(t *testing.T) {
	r := usedRig(t, cardSources)
	r.tt.Scroll(ui.Point{X: snapWidth + overviewWidth/2, Y: snapHeight / 2}, 0, 120)
	settle(r.tt)
	for _, label := range []string{"Invoice rules, web pages", "Old files, web pages", "tax codes, searches"} {
		if err := r.tt.Click(label); err != nil {
			t.Fatalf("%v: %q", err, r.tt.Texts())
		}
		settle(r.tt)
	}
	if want := []string{"https://tax.example.com/invoice-rules"}; !slices.Equal(r.tt.OpenedURLs(), want) {
		t.Errorf("the clicks opened %q, want %q", r.tt.OpenedURLs(), want)
	}
	for _, c := range []struct {
		label, item, copied string
		opens               bool
	}{
		{"Invoice rules, web pages", "Copy address", "https://tax.example.com/invoice-rules", true},
		{"Old files, web pages", "Copy address", "ftp://files.example.com/old", false},
		{"tax codes, searches", "Copy", "tax codes", false},
	} {
		if err := r.tt.RightClick(c.label); err != nil {
			t.Fatal(err)
		}
		settle(r.tt)
		if got := r.shows("Open in browser"); got != c.opens || !r.shows(c.item) || !r.shows("Medium") {
			t.Errorf("the menu of %s offers %q", c.label, r.tt.Texts())
		}
		if err := r.tt.Click(c.item); err != nil {
			t.Fatal(err)
		}
		settle(r.tt)
		if got := r.tt.Clipboard(); got != c.copied {
			t.Errorf("the clipboard of %s holds %q, want %q", c.label, got, c.copied)
		}
	}
	if err := r.tt.RightClick("Invoice rules, web pages"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if err := r.tt.Click("Open in browser"); err != nil {
		t.Fatal(err)
	}
	if n := len(r.tt.OpenedURLs()); n != 2 {
		t.Errorf("Open in browser left %d addresses opened, want 2", n)
	}
}

// Only the addresses of the web are opened in the browser: another scheme would
// open an app or a file.
func TestOnlyTheWebIsOpenedInTheBrowser(t *testing.T) {
	for address, want := range map[string]bool{
		"https://example.com/a": true, "http://example.com:8080/a?x=1": true, "HTTPS://example.com": true,
		"ftp://example.com": false, "file:///etc/passwd": false, "javascript:alert(1)": false, "mailto:a@b.c": false,
		"example.com/a": false, "//example.com": false, "https:///a": false, "": false, "slack://open": false,
	} {
		if got := webAddress(address); got != want {
			t.Errorf("webAddress(%q) = %v, want %v", address, got, want)
		}
	}
}

// The ground under a pointer is on a file that opens, and on no skill.
func TestTheGroundUnderThePointer(t *testing.T) {
	r := usedRig(t, cardFiles)
	row := r.mustFind("costs.csv, spreadsheets")
	before := r.groundOf("costs.csv, spreadsheets")
	r.tt.MoveTo(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	r.tt.Frame()
	if after := r.groundOf("costs.csv, spreadsheets"); after == before {
		t.Error("the pointer on a file that opens left no ground under it")
	}
}

// A row of the page of the sources does what it does in the card: a page has a
// ground under the pointer and opens on a click, and a search has neither.
func TestTheRowsOfTheSourcesPage(t *testing.T) {
	r := usedRig(t, cardSources)
	r.app.openInspection(inspectionTarget{card: cardSources})
	settle(r.tt)
	for label, opens := range map[string]bool{"Invoice rules, web pages": true, "tax codes, searches": false} {
		r.tt.MoveTo(ui.Point{})
		r.tt.Frame()
		before := r.groundOf(label)
		r.tt.MoveTo(r.mustFind(label).Center())
		r.tt.Frame()
		if changed := r.groundOf(label) != before; changed != opens {
			t.Errorf("the pointer on %q changed its ground: %v, want %v", label, changed, opens)
		}
		if err := r.tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settle(r.tt)
	}
	if want := []string{"https://tax.example.com/invoice-rules"}; !slices.Equal(r.tt.OpenedURLs(), want) {
		t.Errorf("the clicks opened %q, want %q", r.tt.OpenedURLs(), want)
	}
}
