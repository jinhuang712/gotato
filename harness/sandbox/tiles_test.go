package sandbox

import (
	"image"
	"testing"
)

// A 4032×3024 photo at limits of 2576 and 3,750,000 takes 2×2 tiles.
func TestPlanTilesOfAPhoto(t *testing.T) {
	area := image.Rect(0, 0, 4032, 3024)
	limits := imageLimits{edge: 2576, pixels: 3_750_000}
	tiles := planTiles(area, limits)
	if len(tiles) != 4 || tiles[3] != image.Rect(1909, 1432, 4032, 3024) {
		t.Fatalf("tiles = %v, want 2×2 ending at the corner", tiles)
	}
	checkTiles(t, area, tiles, limits)
}

// An area within the limits is one tile.
func TestPlanTilesOfASmallArea(t *testing.T) {
	area := image.Rect(10, 20, 110, 70)
	if tiles := planTiles(area, limitsOf(0, 0)); len(tiles) != 1 || tiles[0] != area {
		t.Fatalf("tiles = %v, want the area itself", tiles)
	}
}
