package picture

import (
	"image"
	"image/draw"
	"testing"

	"github.com/jinhuang712/gotato/harness/internal/picture/picturetest"
)

// The place of an image that loses its detail when shrunk is named, and the
// large print that survives is not.
func TestLostDetailNamesFinePrintAndNotLargePrint(t *testing.T) {
	t.Parallel()
	fine := image.Rect(1610, 1290, 1720, 1320)
	img := picturetest.Page(2000, 1500, fine)
	lost := LostDetail(img, img.Bounds(), 1000, 750)
	if len(lost) != 1 || !fine.In(lost[0]) || lost[0].Dx() > 4*detailBlock || lost[0].Dy() > 4*detailBlock {
		t.Fatalf("lost detail at %v, want one place of a few blocks that holds %v", lost, fine)
	}
}

// A part of an image is read in the image's own pixels.
func TestLostDetailOfARegion(t *testing.T) {
	t.Parallel()
	fine := image.Rect(1610, 1290, 1720, 1320)
	img := picturetest.Page(2000, 1500, fine)
	area := image.Rect(1000, 700, 2000, 1500)
	lost := LostDetail(img, area, 500, 400)
	if len(lost) != 1 || !fine.In(lost[0]) || !lost[0].In(area) {
		t.Fatalf("lost detail at %v, want one place inside %v that holds %v", lost, area, fine)
	}
}

// An image sent at its own size, and one with nothing fine in it, lose nothing.
func TestLostDetailOfNothing(t *testing.T) {
	t.Parallel()
	fine := image.Rect(1610, 1290, 1720, 1320)
	if lost := LostDetail(picturetest.Page(2000, 1500, fine), image.Rect(0, 0, 2000, 1500), 2000, 1500); lost != nil {
		t.Errorf("an image sent at its own size lost %v", lost)
	}
	if lost := LostDetail(picturetest.Page(2000, 1500, image.Rectangle{}), image.Rect(0, 0, 2000, 1500), 1000, 750); len(lost) != 0 {
		t.Errorf("an image of large print alone lost %v", lost)
	}
}

// The edge of a large shape is no lost detail where it only grazes a block, nor
// where it runs along the side of one.
func TestLostDetailIsNotAnEdgeBesideABlock(t *testing.T) {
	t.Parallel()
	grazed := image.NewRGBA(image.Rect(0, 0, 2000, 1500))
	draw.Draw(grazed, grazed.Bounds(), image.White, image.Point{}, draw.Src)
	// Its top edge is the last row of a row of blocks, and its left edge the
	// last column of a column of them.
	draw.Draw(grazed, image.Rect(319, 127, 900, 400), image.Black, image.Point{}, draw.Src)
	if lost := LostDetail(grazed, grazed.Bounds(), 1110, 832); len(lost) != 0 {
		t.Errorf("a shape whose edge grazes a block lost %v", lost)
	}
	// A ramp that starts over every 256 pixels: each step lies on the side of a block.
	steps := picturetest.Gradient(2048, 1536)
	if lost := LostDetail(steps, steps.Bounds(), 1136, 852); len(lost) != 0 {
		t.Errorf("steps that lie on the sides of blocks lost %v", lost)
	}
}

// The scan of the image task: the small print in its corner is the place that
// lost most.
func TestLostDetailOfTheReceipt(t *testing.T) {
	t.Parallel()
	img := image.NewRGBA(image.Rect(0, 0, 4032, 3024))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(300, 300, 2300, 520), image.Black, image.Point{}, draw.Src)
	// Print 14 pixels high: strokes 2 pixels wide, 3 apart.
	for x := 3640; x < 3745; x += 5 {
		draw.Draw(img, image.Rect(x, 2960, x+2, 2974), image.Black, image.Point{}, draw.Src)
	}
	width, height := Limits{Edge: 2576, Pixels: 3_750_000}.Fit(4032, 3024)
	lost := LostDetail(img, img.Bounds(), width, height)
	if len(lost) == 0 || !image.Rect(3640, 2960, 3745, 2974).In(lost[0]) {
		t.Fatalf("lost detail at %v, want the small print at x=3640 y=2960 first", lost)
	}
}
