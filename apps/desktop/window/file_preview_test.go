package window

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

// previewed is a rig whose system records the paths it is given.
type previewed struct {
	*rig
	dir              string
	opened, revealed []string
}

func newPreviewed(t *testing.T) *previewed {
	t.Helper()
	p := &previewed{rig: newRig(t), dir: t.TempDir()}
	p.app.opener.open = func(path string) { p.opened = append(p.opened, path) }
	p.app.opener.reveal = func(path string) { p.revealed = append(p.revealed, path) }
	return p
}

// file writes a file and returns it as one handed over.
func (p *previewed) file(name, text string) handed {
	p.t.Helper()
	path := filepath.Join(p.dir, name)
	if err := os.WriteFile(path, []byte(text), 0o700); err != nil {
		p.t.Fatal(err)
	}
	return fileAt(path)
}

// fileAt is the file at path as one handed over.
func fileAt(path string) handed {
	return handed{Label: "File #1", Path: path}
}

// preview shows a file and waits for words of it.
func (p *previewed) preview(f handed, line int, words string) {
	p.t.Helper()
	p.app.previewFile(f, lineAt(line))
	p.until(words, func() bool { return p.shows(words) })
	if got := p.app.panes.shown(); got != paneInspection {
		p.t.Fatalf("the window shows %v, want the file over the conversation", got)
	}
}

// press clicks what has a name, and lets the window rest.
func (p *previewed) press(name string) {
	p.t.Helper()
	if err := p.tt.Click(name); err != nil {
		p.t.Fatal(err)
	}
	settle(p.tt)
}

// passes gives Finder a file and waits for it, by when what was asked for before has
// come too.
func (p *previewed) passes() {
	p.t.Helper()
	settle(p.tt)
	was := len(p.revealed)
	p.app.previewFile(p.file("last.bin", "x"), lineRange{})
	p.until("Finder to show another file", func() bool { return len(p.revealed) > was })
}

// drawn is the box of the picture that shows.
func (p *previewed) drawn(name string) ui.AccessInfo {
	p.t.Helper()
	settle(p.tt)
	info, ok := p.tt.AccessByRole(ui.RoleImage, name)
	if !ok {
		p.t.Fatalf("no picture %q in %q", name, p.tt.Texts())
	}
	return info
}

// Each kind of file is told by its name, in any case.
func TestTheKindOfAFile(t *testing.T) {
	for kind, names := range map[fileKind][]string{
		fileUnknown:  {"a.bin", "a.app", "a.zip", "a", "a.dmg", "a.pkg", "https", ""},
		fileOutside:  {"a.docx", "a.DOCX", "a.xlsx", "a.pptx", "a.csv"},
		filePicture:  {"a.png", "a.JPG", "a.heic", "a.webp"},
		fileMarkdown: {"a.md", "A.MD", "README"},
		fileHTML:     {"a.html", "a.HTM"},
		fileText:     {"a.go", "a.log", "a.txt", "a.sh", "a.command", "a.svg", "Makefile", "go.mod", ".gitignore"},
	} {
		for _, name := range names {
			if got := kindOfPath("/work/" + name); got != kind {
				t.Errorf("%q is of the kind %d, want %d", name, got, kind)
			}
		}
	}
}

// The system opens a document and nothing else: a folder, a file nobody knows and a
// link from a document's name to a script show in Finder, as a document does where
// there is no way to open it.
func TestWhatAPreviewGivesTheSystem(t *testing.T) {
	p := newPreviewed(t)
	folder := func(name string) handed {
		path := filepath.Join(p.dir, name)
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		return fileAt(path)
	}
	link := func(name string, to handed) handed {
		path := filepath.Join(p.dir, name)
		if err := os.Symlink(to.Path, path); err != nil {
			t.Fatal(err)
		}
		return fileAt(path)
	}
	document, script := p.file("lease.docx", "x"), p.file("run.command", "#!/bin/sh")
	marked := folder("drafts.md")
	marked.Label = "Folder #2"
	for _, c := range []struct {
		name  string
		file  handed
		opens bool
	}{
		{"a document", document, true},
		{"an office document", p.file("rent.xlsx", "x"), true},
		{"a link to a document", link("copy.docx", document), true},
		{"a link to a script", link("invoice.docx", script), false},
		{"a file of no known kind", p.file("run.bin", "x"), false},
		{"a folder", folder("work"), false},
		{"an app named as a document", folder("evil.docx"), false},
		{"a folder that says so", marked, false},
		{"a folder named as a text", folder("chart.js"), false},
	} {
		p.opened, p.revealed = nil, nil
		p.app.previewFile(c.file, lineRange{})
		p.until(c.name, func() bool { return len(p.opened)+len(p.revealed) > 0 })
		want := [2][]string{nil, {c.file.Path}}
		if c.opens {
			want = [2][]string{{c.file.Path}, nil}
		}
		if !slices.Equal(p.opened, want[0]) || !slices.Equal(p.revealed, want[1]) {
			t.Errorf("%s: opened %q and revealed %q", c.name, p.opened, p.revealed)
		}
		p.wantPane(c.name, paneBody)
	}
	p.app.opener.open, p.opened, p.revealed = nil, nil, nil
	p.app.previewFile(document, lineRange{})
	p.until("Finder", func() bool { return len(p.revealed) > 0 })
	p.app.opener.reveal = nil
	p.app.previewFile(document, lineRange{})
	p.until("the problem", func() bool { return p.shows("Could not open lease.docx: nothing here can open it.") })
}

// A file that cannot be shown is named with the reason, whatever kind it is, and no
// other is tried in its place. A pipe is not waited for, nor a device read to its end.
func TestAPreviewSaysWhatIsWrong(t *testing.T) {
	p := newPreviewed(t)
	pipe := filepath.Join(p.dir, "pipe.log")
	if err := exec.Command("mkfifo", pipe).Run(); err != nil {
		t.Fatal(err)
	}
	device := filepath.Join(p.dir, "zero.log")
	if err := os.Symlink("/dev/zero", device); err != nil {
		t.Fatal(err)
	}
	locked := p.file("locked.txt", "x")
	if err := os.Chmod(locked.Path, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(locked.Path); err == nil {
		t.Skip("this user may read every file")
	}
	p.file("notes.md", "near")
	t.Chdir(p.dir)
	for _, c := range []struct {
		path, want string
		there      bool
	}{
		{filepath.Join(p.dir, "gone.md"), "Could not open gone.md: it was moved or deleted.", false},
		{filepath.Join(p.dir, "gone.pdf"), "Could not open gone.pdf: it was moved or deleted.", false},
		{filepath.Join(p.dir, "gone"), "Could not open gone: it was moved or deleted.", false},
		{filepath.Join(p.dir, "gone.png"), "Could not open gone.png: it was moved or deleted.", false},
		{"notes.md", "Could not open notes.md: its full path is not known.", false},
		{"file://" + p.dir + "/notes.md", "Could not open notes.md: its full path is not known.", false},
		{"https://example.org/a.pdf", "Could not open a.pdf: its full path is not known.", false},
		{pipe, "Could not open pipe.log: it is not an ordinary file.", true},
		{device, "Could not open zero.log: it is not an ordinary file.", true},
		{locked.Path, "Could not open locked.txt: you do not have permission to read it.", true},
		{p.file("data.txt", "a\x00b").Path, "Could not open data.txt: it is not text.", true},
		{p.file("shot.png", "no picture").Path, "Could not open shot.png: it is not a picture that can be shown here.", true},
	} {
		p.preview(fileAt(c.path), 3, c.want)
		if _, offered := p.tt.AccessNamed(revealLabel); offered != c.there {
			t.Errorf("%s offers Finder: %v", c.path, offered)
		}
	}
	if len(p.opened)+len(p.revealed) != 0 {
		t.Errorf("the system was given %q and %q", p.opened, p.revealed)
	}
	p.press(revealLabel)
	if !slices.Equal(p.revealed, []string{filepath.Join(p.dir, "shot.png")}) {
		t.Errorf("Finder was given %q", p.revealed)
	}
	p.tt.Key(0, ui.KeyEscape)
	p.wantPane("Escape on a problem", paneBody)
}

// painted is the least box around the pixels of a color.
func painted(img *image.RGBA, c color.RGBA) image.Rectangle {
	var box image.Rectangle
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			if img.RGBAAt(x, y) == c {
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return box
}

// A pasted picture shows from its bytes and one on the disk from its file. It fits
// the view with its shape kept, never larger than its pixels are on the screen, and
// scrolls at its actual size.
func TestAPreviewOfAPicture(t *testing.T) {
	p := newPreviewed(t)
	near := func(got, want float32) bool { return got > want-2 && got < want+2 }
	wants := func(what string, got ui.AccessInfo, width, height float32) {
		t.Helper()
		if box := got.UnclippedBounds; !near(box.W, width) || !near(box.H, height) {
			t.Errorf("%s: the picture is %v by %v, want %v by %v", what, box.W, box.H, width, height)
		}
	}
	p.app.previewFile(handed{Label: "Image #2", Data: pngOf(t, 40, 20, teal)}, lineRange{})
	p.until("the pasted picture", func() bool { _, ok := p.tt.AccessByRole(ui.RoleImage, "Image 2"); return ok })
	wants("a small one", p.drawn("Image 2"), 40, 20)
	p.press("Actual size")
	wants("a small one, which has its actual size", p.drawn("Image 2"), 40, 20)
	if _, ok := p.tt.AccessNamed("Fit to window"); ok {
		t.Error("a picture that fits has another size to show")
	}

	wide := p.file("wide.png", string(pngOf(t, 3000, 1500, rust)))
	p.app.previewFile(wide, lineRange{})
	p.until("the picture of the file", func() bool { _, ok := p.tt.AccessByRole(ui.RoleImage, "wide.png"); return ok })
	settle(p.tt)
	fitted := painted(p.tt.Image(), rust)
	if fitted.Dx() < rigWidth/2 || fitted.Dx() > rigWidth-sidebarWidth || !near(float32(fitted.Dx()), float32(2*fitted.Dy())) {
		t.Errorf("the picture that fits is at %v", fitted)
	}
	p.press("Actual size")
	whole := p.drawn("wide.png")
	wants("at its actual size", whole, 3000, 1500)
	p.tt.Scroll(ui.Point{X: rigWidth * 2 / 3, Y: rigHeight / 2}, 200, 300)
	settle(p.tt)
	if box := p.drawn("wide.png").UnclippedBounds; !near(box.X, whole.UnclippedBounds.X-200) || !near(box.Y, whole.UnclippedBounds.Y-300) {
		t.Errorf("scrolled, the picture went from %+v to %+v", whole.UnclippedBounds, box)
	}
	p.tt.SetScale(2)
	wants("on a screen with two pixels to a point", p.drawn("wide.png"), 1500, 750)
	p.press("Fit to window")
	settle(p.tt)
	if got := painted(p.tt.Image(), rust); !near(float32(got.Dx()), float32(2*fitted.Dx())) || !near(float32(got.Dy()), float32(2*fitted.Dy())) {
		t.Errorf("the picture fits at %v on that screen, want it as large as at %v", got, fitted)
	}
}

// bandedPNG is a picture that is rust, with a band of teal at its top and its end.
func bandedPNG(t *testing.T, width, height, band int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(teal), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, band, width, height-band), image.NewUniform(rust), image.Point{}, draw.Src)
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// opens shows a picture with rust in it and returns its box, which it has from the
// first frame that paints any of it.
func (p *previewed) opens(f handed, name string) ui.Rect {
	p.t.Helper()
	p.app.previewFile(f, lineRange{})
	settle(p.tt) // The view comes in before the picture does, and tints nothing by then.
	var first image.Rectangle
	p.pump(name, func() bool {
		first = painted(p.tt.Image(), rust)
		if first.Empty() {
			p.tt.Frame()
		}
		return !first.Empty()
	})
	box := p.drawn(name).UnclippedBounds
	if rests := painted(p.tt.Image(), rust); first != rests {
		p.t.Errorf("%s: the picture is painted at %v before it is at %v", name, first, rests)
	}
	return box
}

// A long screenshot opens at its actual size, from its top, and scrolls to its end.
// What the person chooses after that stays as the window resizes, and Escape gives
// the conversation back.
func TestAPreviewOfALongScreenshot(t *testing.T) {
	const width, height, band = 645, 4000, 50 // points, on a screen with two pixels to each
	p := newPreviewed(t)
	p.tt.SetScale(2)
	shot := p.file("long.png", bandedPNG(t, 2*width, 2*height, 2*band))
	top := p.opens(shot, "long.png")
	if top.W != width || top.H != height {
		t.Fatalf("the screenshot is %v by %v, want %v by %v", top.W, top.H, width, height)
	}
	if got := painted(p.tt.Image(), teal); got.Dx() != 2*width || got.Dy() != 2*band || got.Min.Y != int(2*top.Y) {
		t.Errorf("the first rows show at %v, with the screenshot at %+v", got, top)
	}
	middle := ui.Point{X: top.X + top.W/2, Y: rigHeight / 2}
	p.tt.Scroll(middle, 200, 2*height)
	if end := p.drawn("long.png").UnclippedBounds; end.X != top.X || end.Y+end.H != rigHeight-inspectionInset-inspectionPad {
		t.Errorf("scrolled to its end, the screenshot went from %+v to %+v", top, end)
	}
	if got := painted(p.tt.Image(), teal); got.Dy() != 2*band {
		t.Errorf("the last rows show at %v", got)
	}

	p.press("Fit to window")
	for _, wide := range []float32{rigWidth, rigWidth + 200, rigWidth} {
		p.tt.Resize(wide, rigHeight)
		if box := p.drawn("long.png").UnclippedBounds; box.H >= rigHeight {
			t.Errorf("in a window %v wide, the screenshot that fits is %v high", wide, box.H)
		}
	}
	p.press("Actual size")
	p.tt.Resize(rigWidth/2, rigHeight)
	if box := p.drawn("long.png").UnclippedBounds; box.W != width {
		t.Errorf("in a narrow window, the screenshot at its actual size is %v wide", box.W)
	}
	p.tt.Resize(rigWidth, rigHeight)
	p.tt.Key(0, ui.KeyEscape)
	p.wantPane("Escape on a screenshot", paneBody)
	if !p.typing() {
		t.Error("the composer has no focus after the screenshot")
	}
	if again := p.opens(shot, "long.png"); again != top {
		t.Errorf("opened again, the screenshot is at %+v, want %+v", again, top)
	}
}

// A picture opens whole, but for a long one that scrolls down alone at the size its
// pixels have on the screen. A window that grows changes that for none.
func TestTheSizeAPictureOpensAt(t *testing.T) {
	for name, c := range map[string]struct {
		width, height int
		scale, zoom   float32
		scrolls       bool
	}{
		"a page":                      {600, 1799, 1, 1, false},
		"a long one":                  {600, 1800, 1, 1, true},
		"a wide one":                  {3000, 900, 1, 1, false},
		"a long one that fits":        {100, 400, 1, 1, false},
		"a long one that is too wide": {1290, 8000, 1, 1, false},
		"the same on a dense screen":  {1290, 8000, 2, 1, true},
		"the same in a zoomed window": {1290, 8000, 2, 1.5, true},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPreviewed(t)
			p.tt.SetScale(c.scale)
			p.tt.SetZoom(c.zoom)
			shot := p.file("shot.png", string(pngOf(t, c.width, c.height, rust)))
			opened := p.opens(shot, "shot.png")
			p.tt.Resize(2*rigWidth, rigHeight)
			for when, box := range map[string]ui.Rect{"at first": opened, "in a larger window": p.drawn("shot.png").UnclippedBounds} {
				if scrolls := box.H > rigHeight/c.zoom; scrolls != c.scrolls {
					t.Errorf("%s the picture is %v by %v, want it to scroll: %v", when, box.W, box.H, c.scrolls)
				}
			}
		})
	}
}

// The system draws a picture the toolkit cannot read, at its own size and not at
// that of a tile, and what it cannot draw either is a problem.
func TestAPreviewOfAPictureTheSystemDraws(t *testing.T) {
	p := newPreviewed(t)
	var asked int
	p.app.cfg.Preview = func(_ context.Context, path string, pixels int) (image.Image, error) {
		if filepath.Base(path) != "photo.heic" {
			return nil, errors.New("no picture")
		}
		asked = pixels
		img, _, err := image.Decode(bytes.NewReader(pngOf(t, 300, 200, teal)))
		return img, err
	}
	p.app.previewFile(p.file("photo.heic", "ftypheic"), lineRange{})
	p.until("the photo", func() bool { _, ok := p.tt.AccessByRole(ui.RoleImage, "photo.heic"); return ok })
	if box := p.drawn("photo.heic").UnclippedBounds; asked != pictureEdge || box.W != 300 || box.H != 200 {
		t.Errorf("asked for %d pixels, the photo is at %+v", asked, box)
	}
	p.preview(p.file("broken.heic", "x"), 0, "Could not open broken.heic: it is not a picture that can be shown here.")
}

// A picture that claims more pixels than the window holds is refused by its header.
func TestAPreviewOfAPictureThatClaimsTooMuch(t *testing.T) {
	const sides = "\xff\xff\xff\xff" // 65,535 by 65,535 pixels
	if _, err := decodePicture([]byte("GIF89a" + sides + "\x00\x00\x00")); !errors.Is(err, errFileUndrawn) {
		t.Errorf("the picture is refused with %v", err)
	}
}

// A file that is still read as its view closes is let go: what comes of it later
// changes neither the file that shows by then nor the conversation.
func TestAPreviewThatClosedShowsNothing(t *testing.T) {
	p := newPreviewed(t)
	began, let := make(chan context.Context, 1), make(chan struct{})
	p.app.cfg.Preview = func(ctx context.Context, _ string, _ int) (image.Image, error) {
		began <- ctx
		<-let
		img, _, err := image.Decode(bytes.NewReader(pngOf(t, 300, 200, teal)))
		return img, err
	}
	p.app.previewFile(p.file("slow.heic", "x"), lineRange{})
	settle(p.tt)
	ctx := <-began
	p.preview(p.file("main.go", "package main\n"), 0, "package main")
	if ctx.Err() == nil {
		t.Error("the file that closed is still drawn")
	}
	close(let)
	p.passes()
	if !p.shows("package main") || p.shows("slow.heic") {
		t.Errorf("the window shows %q", p.tt.Texts())
	}
	// A folder found late closes no other view.
	folder := filepath.Join(p.dir, "chart.js")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	p.app.previewFile(fileAt(folder), lineRange{})
	p.app.openSettings(pageKeymap)
	p.passes()
	p.wantPane("Settings over a folder", paneSettings)
}

// A document is opened for a person who still waits for it, and not for one who went
// elsewhere.
func TestADocumentThatComesLateOpensNothing(t *testing.T) {
	p := newPreviewed(t)
	p.app.previewFile(p.file("lease.docx", "x"), lineRange{})
	p.app.OpenSearch()
	p.passes()
	p.wantPane("the search", paneSearch)
	if len(p.opened) != 0 {
		t.Errorf("the system was given %q", p.opened)
	}
}
