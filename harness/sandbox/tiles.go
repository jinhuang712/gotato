package sandbox

import (
	"image"

	"github.com/jinhuang712/gotato/harness/internal/picture"
)

const (
	// maxTiles is the most tiles view cuts an image into.
	maxTiles = 16
	// tileOverlapShare is the part of a tile, 1 in this many, that a tile
	// shares with its neighbor.
	tileOverlapShare = 10
)

// tileLength is the length of each of n tiles that cover total pixels, each
// sharing a tenth of a tile with its neighbor.
func tileLength(total, n int) int {
	parts := (tileOverlapShare-1)*n + 1
	return min(total, (tileOverlapShare*total+parts-1)/parts)
}

// tileStarts returns where each of n tiles of length starts along total
// pixels, spread so the last ends at total.
func tileStarts(total, n, length int) []int {
	starts := make([]int, n)
	for i := 1; i < n; i++ {
		starts[i] = i * (total - length) / (n - 1)
	}
	return starts
}

// planTiles cuts area into the fewest tiles that each fit l, in rows from the
// top left, or returns nil when that takes more than maxTiles.
func planTiles(area image.Rectangle, l picture.Limits) []image.Rectangle {
	w, h := area.Dx(), area.Dy()
	for count := 1; count <= maxTiles; count++ {
		for cols := 1; cols <= count; cols++ {
			if count%cols != 0 {
				continue
			}
			rows := count / cols
			tw, th := tileLength(w, cols), tileLength(h, rows)
			if l.Fits(tw, th) {
				return gridOf(area, cols, rows, image.Pt(tw, th))
			}
		}
	}
	return nil
}

// gridOf is the cols×rows tiles of size that cover area.
func gridOf(area image.Rectangle, cols, rows int, size image.Point) []image.Rectangle {
	xs := tileStarts(area.Dx(), cols, size.X)
	ys := tileStarts(area.Dy(), rows, size.Y)
	tiles := make([]image.Rectangle, 0, cols*rows)
	for _, y := range ys {
		for _, x := range xs {
			at := area.Min.Add(image.Pt(x, y))
			tiles = append(tiles, image.Rectangle{Min: at, Max: at.Add(size)})
		}
	}
	return tiles
}
