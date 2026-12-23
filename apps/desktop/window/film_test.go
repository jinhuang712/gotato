package window

import (
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// filmDir names the directory film strips are written to. It is unset in a
// normal test run, which then steps the clock and writes nothing.
const filmDir = "GOTATO_FILM_DIR"

// The step of a film strip's clock, and how many frames a strip holds in
// one row of its sheet.
const (
	filmStep    = 16 * time.Millisecond
	filmPerRow  = 4
	filmGutterP = 4
)

// film collects the frames of one motion, cut to one part of the window,
// and writes them as one sheet, frame after frame from left to right.
type film struct {
	t      *testing.T
	tt     *ui.Tester
	name   string
	cut    ui.Rect
	frames []*image.RGBA
}

// newFilm starts a strip of the part cut of the window tt draws, in DIPs. A
// zero cut keeps the whole window.
func newFilm(t *testing.T, tt *ui.Tester, name string, cut ui.Rect) *film {
	t.Helper()
	return &film{t: t, tt: tt, name: name, cut: cut}
}

// filming reports whether the strips are kept: only then is a frame copied.
func filming() bool { return os.Getenv(filmDir) != "" }

// shoot keeps the frame tt drew last, when the strips are kept.
func (f *film) shoot() {
	if !filming() {
		return
	}
	img := f.tt.Image()
	r := img.Bounds()
	if f.cut.W > 0 {
		s := float32(r.Dx()) / float32(f.width())
		r = image.Rect(int(f.cut.X*s), int(f.cut.Y*s), int((f.cut.X+f.cut.W)*s), int((f.cut.Y+f.cut.H)*s)).Intersect(img.Bounds())
	}
	frame := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(frame, frame.Bounds(), img, r.Min, draw.Src)
	f.frames = append(f.frames, frame)
}

// width is the width in DIPs of the windows strips are shot in.
func (f *film) width() int { return rigWidth }

// roll steps the clock n times by filmStep and keeps a frame after each.
// When no strip is kept it moves the clock as far in one step.
func (f *film) roll(n int) {
	if !filming() {
		f.tt.Advance(time.Duration(n) * filmStep)
		return
	}
	for range n {
		f.tt.Advance(filmStep)
		f.shoot()
	}
}

// save writes the sheet when filmDir is set.
func (f *film) save() {
	f.t.Helper()
	dir := os.Getenv(filmDir)
	if dir == "" || len(f.frames) == 0 {
		return
	}
	w, h := f.frames[0].Bounds().Dx(), f.frames[0].Bounds().Dy()
	cols := min(filmPerRow, len(f.frames))
	rows := (len(f.frames) + cols - 1) / cols
	sheet := image.NewRGBA(image.Rect(0, 0, cols*(w+filmGutterP), rows*(h+filmGutterP)))
	for i, fr := range f.frames {
		at := image.Pt((i%cols)*(w+filmGutterP), (i/cols)*(h+filmGutterP))
		draw.Draw(sheet, fr.Bounds().Add(at), fr, image.Point{}, draw.Src)
	}
	out, err := os.Create(filepath.Join(dir, f.name+".png"))
	if err != nil {
		f.t.Fatal(err)
	}
	if err := png.Encode(out, sheet); err != nil {
		f.t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		f.t.Fatal(err)
	}
}
