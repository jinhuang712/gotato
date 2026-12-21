package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"testing"
)

// Check the actual bytes that SetIcon receives, including the cell the
// moving opening leaves ahead of the cursor in both appearances.
func TestDockAssets(t *testing.T) {
	var dock dockMotion
	if err := dock.loadFrames(); err != nil {
		t.Fatal(err)
	}
	rim := [...][2]int{{4, 2}, {4, 1}, {3, 0}, {2, 0}, {1, 0}, {0, 1}, {0, 2}, {0, 3}, {1, 4}, {2, 4}, {3, 4}, {4, 3}}
	for palette, frames := range [][dockFrameCount][]byte{dock.light, dock.dark} {
		for i, data := range frames {
			pic, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			pixels := image.NewRGBA(pic.Bounds())
			draw.Draw(pixels, pic.Bounds(), pic, image.Point{}, draw.Src)
			// The 1024-unit design is rendered at 1/4 scale.
			at := func(xy [2]int) color.RGBA {
				return pixels.RGBAAt(64+32*xy[0], 64+32*xy[1])
			}
			if got := at(rim[i]); got != (color.RGBA{G: 173, B: 216, A: 255}) {
				t.Errorf("palette %d frame %d cursor = %v", palette, i, got)
			}
			if gap := at(rim[(i+1)%len(rim)]); (palette == 0 && gap.R < 210) || (palette == 1 && gap.R > 75) {
				t.Errorf("palette %d frame %d has no opening: %v", palette, i, gap)
			}
		}
	}
}
