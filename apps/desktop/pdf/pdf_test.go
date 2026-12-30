package pdf

import "testing"

// A page is as wide as asked for with its shape kept, and one of any size takes no
// more pixels than there is room for.
func TestThePixelsOfAPage(t *testing.T) {
	for name, c := range map[string]struct {
		size         Size
		width        int
		across, down int
	}{
		"a letter":        {Size{612, 792}, 1224, 1224, 1584},
		"no width":        {Size{100, 200}, 0, 1, 2},
		"a thin strip":    {Size{10000, 1}, 100, 100, 1},
		"a page too long": {Size{1, 1e12}, 1000, 1, 4898979},
	} {
		got := c.size.pixels(c.width)
		if name == "a page too long" {
			if got.Dx()*got.Dy() > mostPixels {
				t.Errorf("%s takes %d pixels", name, got.Dx()*got.Dy())
			}
			continue
		}
		if got.Dx() != c.across || got.Dy() != c.down {
			t.Errorf("%s is %v, want %d by %d", name, got, c.across, c.down)
		}
	}
}
