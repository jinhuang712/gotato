package sandbox

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
)

// maxDecodePixels is the most pixels of an image view decodes: 4 bytes each in
// memory, and a copy to turn it upright.
const maxDecodePixels = 100_000_000

var (
	errNoSize        = errors.New("it states no size")
	errTooManyPixels = errors.New("it has too many pixels")
)

// picture is an image file with a size view knows.
type picture struct {
	data   []byte
	format imageFormat
	// from names the format the file was converted from, or is "".
	from string
	// orientation is how the stored pixels lie in the upright image, whose size
	// is width and height.
	orientation   orientation
	width, height int
}

// pictureOf returns data, a file of format, as a picture.
func pictureOf(data []byte, format imageFormat) (picture, error) {
	size, turned, err := measure(data, format)
	if err != nil {
		return picture{}, err
	}
	return picture{data: data, format: format, orientation: turned, width: size.X, height: size.Y}, nil
}

// measure reads the size of an image as a person sees it, and its orientation,
// from data: its file, or the head of it that states them.
func measure(data []byte, format imageFormat) (size image.Point, turned orientation, err error) {
	turned = orientationUpright
	if format.mime == mimeWebP {
		size.X, size.Y = webpSize(data)
	} else {
		config, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return image.Point{}, turned, err
		}
		turned = orientationOf(data, format.mime)
		size.X, size.Y = turned.upright(config.Width, config.Height)
	}
	if size.X <= 0 || size.Y <= 0 {
		return image.Point{}, turned, errNoSize
	}
	return size, turned, nil
}

// decode returns the pixels of p upright.
func (p picture) decode() (*image.RGBA, error) {
	// [LIVENESS] decoding holds 4 bytes a pixel twice over, so a huge image would take the machine's memory.
	if p.width*p.height > maxDecodePixels {
		return nil, errTooManyPixels
	}
	stored, err := decodeRGBA(p.data)
	if err != nil {
		return nil, err
	}
	return p.orientation.turn(stored), nil
}

// sendMIME is the format p is encoded in to be sent: a PNG for a picture
// without loss, and a JPEG for one with it.
func (p picture) sendMIME() string {
	if p.format.mime == mimePNG || p.format.mime == mimeGIF {
		return mimePNG
	}
	return mimeJPEG
}

// decodeRGBA decodes data into an RGBA image whose bounds start at 0, 0. What is
// clear in it is white, as on a page: a JPEG has no clear pixels, and without a
// ground of their own they count as black.
func decodeRGBA(data []byte) (*image.RGBA, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	out := image.NewRGBA(image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()))
	draw.Draw(out, out.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds(), src, src.Bounds().Min, draw.Over)
	return out, nil
}

// partOf returns the part r of img, which shares its pixels.
func partOf(img *image.RGBA, r image.Rectangle) *image.RGBA {
	r = r.Intersect(img.Rect)
	if r.Empty() {
		return &image.RGBA{}
	}
	return &image.RGBA{Pix: img.Pix[img.PixOffset(r.Min.X, r.Min.Y):], Stride: img.Stride, Rect: r}
}
