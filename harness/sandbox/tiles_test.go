package sandbox

import (
	"image"
	"testing"

	"github.com/jinhuang712/gotato/harness/internal/picture"
)

// A 4032×3024 photo at limits of 2576 and 3,750,000 takes 2×2 tiles.
func TestPlanTilesOfAPhoto(t *testing.T) {
	t.Parallel()
	area := image.Rect(0, 0, 4032, 3024)
	limits := picture.Limits{Edge: 2576, Pixels: 3_750_000}
	tiles := planTiles(area, limits)
	if len(tiles) != 4 || tiles[3] != image.Rect(1909, 1432, 4032, 3024) {
		t.Fatalf("tiles = %v, want 2×2 ending at the corner", tiles)
	}
	checkTiles(t, area, tiles, limits)
}

// checkTiles fails when tiles leave area, miss a pixel of it, break a limit,
// or share less than a tenth of a tile with a neighbor.
func checkTiles(t *testing.T, area image.Rectangle, tiles []image.Rectangle, limits picture.Limits) {
	t.Helper()
	covered := image.Rectangle{}
	for i, tile := range tiles {
		if !tile.In(area) || !limits.Fits(tile.Dx(), tile.Dy()) {
			t.Fatalf("tile %v leaves %v or breaks the limits", tile, area)
		}
		covered = covered.Union(tile)
		if i > 0 && tiles[i-1].Min.Y == tile.Min.Y && tiles[i-1].Max.X-tile.Min.X < tile.Dx()/tileOverlapShare {
			t.Fatalf("tiles %v and %v share less than a tenth", tiles[i-1], tile)
		}
	}
	if covered != area {
		t.Fatalf("tiles cover %v, want %v", covered, area)
	}
}

// An area within the limits is one tile.
func TestPlanTilesOfASmallArea(t *testing.T) {
	t.Parallel()
	area := image.Rect(10, 20, 110, 70)
	if tiles := planTiles(area, picture.LimitsOf(0, 0)); len(tiles) != 1 || tiles[0] != area {
		t.Fatalf("tiles = %v, want the area itself", tiles)
	}
}
