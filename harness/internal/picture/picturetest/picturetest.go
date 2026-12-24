// Package picturetest makes the images that the tests of pictures look at.
package picturetest

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math/rand/v2"
	"testing"
)

// Gradient is a width×height image whose red is x and green is y, mod 256.
func Gradient(width, height int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), 0, 255})
		}
	}
	return img
}

// Page is a white width×height image with large black squares, as large print,
// and one patch of lines a pixel wide, as print too small to shrink.
func Page(width, height int, fine image.Rectangle) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	const margin, square = 100, 200
	for x := margin; x+square < width/2; x += 2 * square {
		draw.Draw(img, image.Rect(x, margin, x+square, margin+square), image.Black, image.Point{}, draw.Src)
	}
	for y := fine.Min.Y; y < fine.Max.Y; y += 2 {
		draw.Draw(img, image.Rect(fine.Min.X, y, fine.Max.X, y+1), image.NewUniform(color.Black), image.Point{}, draw.Src)
	}
	return img
}

// Noise is a width×height image of random pixels, which no encoding makes
// small: a PNG of it takes about 3 bytes a pixel.
func Noise(width, height int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range img.Pix {
		img.Pix[i] = uint8(rng.Uint32())
	}
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	return img
}

// PNG is img as a PNG.
func PNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
