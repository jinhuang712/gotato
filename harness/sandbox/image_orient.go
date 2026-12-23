package sandbox

import "image"

// orientation is an EXIF orientation: how the stored pixels map to the
// upright image.
type orientation int

// orientationUpright is the orientation of an image stored upright; the
// orientations from 5 on swap width and height.
const (
	orientationUpright orientation = 1
	orientationSwaps   orientation = 5
	orientationLast    orientation = 8
)

// sourceOf maps pixel x, y of the upright image to the stored pixel of a
// w×h stored image, for each orientation.
var sourceOf = map[orientation]func(x, y, w, h int) (int, int){
	2: func(x, y, w, _ int) (int, int) { return w - 1 - x, y },
	3: func(x, y, w, h int) (int, int) { return w - 1 - x, h - 1 - y },
	4: func(x, y, _, h int) (int, int) { return x, h - 1 - y },
	5: func(x, y, _, _ int) (int, int) { return y, x },
	6: func(x, y, _, h int) (int, int) { return y, h - 1 - x },
	7: func(x, y, w, h int) (int, int) { return w - 1 - y, h - 1 - x },
	8: func(x, y, w, _ int) (int, int) { return w - 1 - y, x },
}

// upright returns the size of a w×h stored image once turned upright.
func (o orientation) upright(w, h int) (width, height int) {
	if o >= orientationSwaps {
		return h, w
	}
	return w, h
}

// turn returns src turned upright by o.
func (o orientation) turn(src *image.RGBA) *image.RGBA {
	from, ok := sourceOf[o]
	if !ok {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	uw, uh := o.upright(w, h)
	out := image.NewRGBA(image.Rect(0, 0, uw, uh))
	for y := range uh {
		for x := range uw {
			sx, sy := from(x, y, w, h)
			copy(out.Pix[out.PixOffset(x, y):][:4], src.Pix[src.PixOffset(sx, sy):][:4])
		}
	}
	return out
}
