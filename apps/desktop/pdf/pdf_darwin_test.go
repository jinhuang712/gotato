package pdf_test

import (
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/apps/desktop/pdf"
	"github.com/jinhuang712/gotato/apps/desktop/pdf/pdftest"
)

var (
	white = color.RGBA{255, 255, 255, 255}
	red   = color.RGBA{255, 0, 0, 255}
	green = color.RGBA{0, 255, 0, 255}
)

func written(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a file.pdf")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Each page is drawn upright and in its shape, on white paper, with what was filled
// into its form.
func TestThePagesOfAPDF(t *testing.T) {
	corner := "1 0 0 rg 0 0 50 50 re f"
	path := written(t, pdftest.File(
		pdftest.Page{Width: 100, Height: 200, Draws: corner},
		pdftest.Page{Width: 100, Height: 200, Turn: 90, Draws: corner},
		pdftest.Page{Width: 100, Height: 200, Turn: 180, Draws: corner},
		pdftest.Page{Width: 100, Height: 200, Turn: 270, Draws: corner},
		pdftest.Page{Width: 100, Height: 200, Field: "0 1 0 rg 0 0 50 50 re f"},
	))
	sizes, err := pdf.Pages(path)
	if err != nil {
		t.Fatal(err)
	}
	up, side := pdf.Size{Width: 100, Height: 200}, pdf.Size{Width: 200, Height: 100}
	if want := []pdf.Size{up, side, up, side, up}; !slices.Equal(sizes, want) {
		t.Fatalf("the pages are %v, want %v", sizes, want)
	}
	for i, c := range []struct {
		inked image.Point
		ink   color.RGBA
	}{
		{image.Pt(25, 175), red}, {image.Pt(25, 25), red}, {image.Pt(75, 25), red}, {image.Pt(175, 75), red}, {image.Pt(25, 175), green},
	} {
		img, err := pdf.Draw(path, i, 2*int(sizes[i].Width))
		if err != nil {
			t.Fatal(err)
		}
		if got := img.Bounds().Size(); got != image.Pt(2*int(sizes[i].Width), 2*int(sizes[i].Height)) {
			t.Errorf("page %d is %v", i, got)
		}
		for _, at := range []image.Point{{25, 25}, {75, 25}, {25, 175}, {75, 175}, {175, 25}, {175, 75}, {25, 75}} {
			if float64(at.X) > sizes[i].Width || float64(at.Y) > sizes[i].Height {
				continue
			}
			want := white
			if at == c.inked {
				want = c.ink
			}
			if got := img.RGBAAt(2*at.X, 2*at.Y); got != want {
				t.Errorf("page %d has %v at %v, want %v", i, got, at, want)
			}
		}
	}
	if _, err := pdf.Draw(path, len(sizes), 100); !errors.Is(err, pdf.ErrUnreadable) {
		t.Errorf("a page past the last: %v", err)
	}
}

// What is no PDF has no pages.
func TestWhatIsNoPDF(t *testing.T) {
	whole := pdftest.File(pdftest.Page{Width: 100, Height: 200})
	for name, data := range map[string][]byte{"nothing": nil, "words": []byte("# Harbor"), "a start": whole[:20], "no pages": pdftest.File()} {
		if sizes, err := pdf.Pages(written(t, data)); !errors.Is(err, pdf.ErrUnreadable) {
			t.Errorf("%s: %v, %v", name, sizes, err)
		}
	}
	if _, err := pdf.Pages(filepath.Join(t.TempDir(), "gone.pdf")); !errors.Is(err, pdf.ErrUnreadable) {
		t.Errorf("a file that is gone: %v", err)
	}
	if _, err := pdf.Pages(written(t, pdftest.Locked())); !errors.Is(err, pdf.ErrLocked) {
		t.Errorf("a file with a password: %v", err)
	}
}

// Pages are drawn at the same time.
func TestDrawingAtTheSameTime(t *testing.T) {
	path := written(t, pdftest.File(slices.Repeat([]pdftest.Page{{Width: 100, Height: 200, Draws: "1 0 0 rg 0 0 100 200 re f"}}, 8)...))
	var all sync.WaitGroup
	for page := range 8 {
		all.Go(func() {
			img, err := pdf.Draw(path, page, 300)
			if err != nil || img.RGBAAt(150, 300) != red {
				t.Errorf("page %d: %v", page, err)
			}
		})
	}
	all.Wait()
}
