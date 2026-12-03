package sandbox

import (
	"image"
	"image/color"
	"testing"
)

// fit keeps an image within both limits and keeps its shape.
func TestFitKeepsBothLimits(t *testing.T) {
	l := imageLimits{edge: 2576, pixels: 3_750_000}
	for _, size := range []image.Point{{4032, 3024}, {10000, 100}, {100, 10000}, {2000, 1500}} {
		w, h := l.fit(size.X, size.Y)
		if !l.fits(w, h) {
			t.Fatalf("%v fits as %d×%d, over the limits", size, w, h)
		}
		if ratio, got := float64(size.X)/float64(size.Y), float64(w)/float64(h); got/ratio < 0.95 || got/ratio > 1.05 {
			t.Fatalf("%v fits as %d×%d, its shape lost", size, w, h)
		}
	}
}

// Each orientation turns a 2×1 image of a red and a blue pixel upright.
func TestOrientationTurn(t *testing.T) {
	red, blue := color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}
	stored := image.NewRGBA(image.Rect(0, 0, 2, 1))
	stored.SetRGBA(0, 0, red)
	stored.SetRGBA(1, 0, blue)
	// where the red pixel lands upright, for each orientation
	want := map[orientation]image.Point{1: {0, 0}, 2: {1, 0}, 3: {1, 0}, 4: {0, 0}, 5: {0, 0}, 6: {0, 0}, 7: {0, 1}, 8: {0, 1}}
	for o, at := range want {
		img := o.turn(stored)
		if img.RGBAAt(at.X, at.Y) != red {
			t.Fatalf("orientation %d: red is not at %v in %v", o, at, img.Bounds())
		}
	}
}
