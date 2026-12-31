package window

import (
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/pdf/pdftest"
)

// lease is a PDF of some pages, each with a heading, lines of text and a field that
// was filled in.
func lease(pages int) string {
	text := "BT /B 26 Tf 72 690 Td (Lease of the harbor office) Tj /F 12 Tf 0 -44 Td 20 TL (The shop rents the office at the harbor for two years.) Tj T* (Rent is due on the first day of each month.) Tj T* (Either side may end the lease with three months of notice.) Tj ET 0.6 w 72 470 m 340 470 l S BT /F 10 Tf 72 455 Td (Signature) Tj ET"
	field := "BT /F 16 Tf 0.1 0.25 0.7 rg 76 478 Td (S. Tanaka) Tj ET"
	return string(pdftest.File(slices.Repeat([]pdftest.Page{{Width: 612, Height: 792, Draws: text, Field: field}}, pages)...))
}

// pageBox is where a page of a PDF is drawn, once it is.
func (d *deskRig) pageBox(name string) ui.AccessInfo {
	d.t.Helper()
	var box ui.AccessInfo
	d.k.until(name, func() bool {
		var ok bool
		box, ok = d.tt.AccessByRole(ui.RoleImage, name)
		return ok
	})
	return box
}

// A PDF shows its pages on the page of the files, each with its number, as wide as there
// is room, and only those near what shows are drawn.
func TestAPDF(t *testing.T) {
	d := newDeskRig(t)
	var opened []string
	d.app.opener.open = func(path string) { opened = append(opened, path) }
	path := writeVersion(t, d.root, "lease.pdf", lease(1200))
	d.app.previewFile(fileAt(path), lineRange{})
	box := d.pageBox("Page 1 of 1,200").UnclippedBounds
	d.saysAll("Page 1 of 1,200", "1 of 1,200", "Toggle files")
	d.saysNone("Code", "Inline", "Compare with HEAD")
	if ratio := box.H / box.W; ratio < 1.29 || ratio > 1.30 {
		t.Errorf("a page is %v by %v", box.W, box.H)
	}
	if _, ok := d.tt.AccessByRole(ui.RoleImage, "Page 9 of 1,200"); ok {
		t.Error("a page far below is drawn")
	}
	d.app.edge.rest(edgeUsual)
	d.k.rest()
	if beside := d.pageBox("Page 1 of 1,200").UnclippedBounds; beside.W >= box.W {
		t.Errorf("beside the conversation a page is %v wide, and was %v", beside.W, box.W)
	}
	d.tt.Scroll(ui.Point{X: 1000, Y: 500}, 0, 2*(d.pageBox("Page 1 of 1,200").UnclippedBounds.H+paperFoot))
	d.k.rest()
	d.saysAll("Page 3 of 1,200")
	d.k.click("Open in default app")
	d.k.until("the app", func() bool { return slices.Equal(opened, []string{path}) })
}

// A PDF that cannot be read says why, and one outside the folder shows alone.
func TestAPDFThatDoesNotShow(t *testing.T) {
	p := newPreviewed(t)
	p.preview(p.file("words.pdf", "# Harbor"), 0, "Could not open words.pdf: it is not a PDF that can be shown here.")
	p.preview(p.file("locked.pdf", string(pdftest.Locked())), 0, "Could not open locked.pdf: it needs a password.")
	p.preview(fileAt(filepath.Join(p.dir, "gone.pdf")), 0, "Could not open gone.pdf: it was moved or deleted.")
	whole := p.file("lease.pdf", lease(2))
	p.preview(whole, 0, "2 of 2")
	if texts := strings.Join(p.tt.Texts(), " "); strings.Contains(texts, "Toggle files") {
		t.Errorf("a file outside the folder has a tree: %s", texts)
	}
	// Pages that are gone by the time they are drawn say so.
	many := p.file("many.pdf", lease(40))
	p.app.previewFile(many, lineRange{})
	p.until("the pages", func() bool { return p.shows("1 of 40") })
	if err := os.WriteFile(many.Path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	p.tt.Scroll(ui.Point{X: 600, Y: 400}, 0, 9000)
	p.until("a page that is gone", func() bool { return p.shows("This page could not be drawn") })
}

// A PDF as a person sees it.
func TestSnapshotPDF(t *testing.T) {
	size := image.Pt(1280, 860)
	deskScene{"desk-pdf", size, func(d *deskRig) {
		d.shown("lease.pdf", lease(12))
		d.pageBox("Page 1 of 12")
	}}.draw(t)
	deskScene{"desk-pdf-beside", size, func(d *deskRig) {
		d.app.edge.rest(edgeUsual)
		d.shown("lease.pdf", lease(12))
		d.pageBox("Page 1 of 12")
	}}.draw(t)
}
