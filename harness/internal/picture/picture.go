package picture

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
)

// MaxDecodePixels is the most pixels of an image that is decoded: 4 bytes each
// in memory, and a copy to turn it upright.
const MaxDecodePixels = 100_000_000

var (
	errNoSize = errors.New("it states no size")
	// ErrTooManyPixels is why an image over MaxDecodePixels is not decoded.
	ErrTooManyPixels = errors.New("it has too many pixels")
)

// Picture is an image file with a known size.
type Picture struct {
	data   []byte
	Format Format
	// From names the format the file was converted from, or is "".
	From string
	// Orientation is how the stored pixels lie in the upright image, whose size
	// is Width and Height.
	Orientation   Orientation
	Width, Height int
}

// Of returns data, a file of format, as a picture.
func Of(data []byte, format Format) (Picture, error) {
	size, turned, err := Measure(data, format)
	if err != nil {
		return Picture{}, err
	}
	return Picture{data: data, Format: format, Orientation: turned, Width: size.X, Height: size.Y}, nil
}

// Measure reads the size of an image as a person sees it, and its orientation,
// from data: its file, or the head of it that states them.
func Measure(data []byte, format Format) (size image.Point, turned Orientation, err error) {
	turned = Upright
	if format.MIME == MIMEWebP {
		size.X, size.Y = webpSize(data)
	} else {
		config, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return image.Point{}, turned, err
		}
		turned = orientationOf(data, format.MIME)
		size.X, size.Y = turned.upright(config.Width, config.Height)
	}
	if size.X <= 0 || size.Y <= 0 {
		return image.Point{}, turned, errNoSize
	}
	return size, turned, nil
}

// AsIs returns the file itself without its metadata, when a model held to l
// reads the image as it is stored. An image that is turned, moves or is too
// large has to be decoded first, and so does one whose metadata cannot be
// found.
func (p Picture) AsIs(l Limits) ([]byte, bool) {
	if p.Orientation != Upright || p.Format.MIME == MIMEGIF || !l.Fits(p.Width, p.Height) {
		return nil, false
	}
	data, ok := stripMetadata(p.data, p.Format.MIME)
	return data, ok && len(data) <= l.Bytes
}

// Decode returns the pixels of p upright.
func (p Picture) Decode() (*image.RGBA, error) {
	// [LIVENESS] decoding holds 4 bytes a pixel twice over, so a huge image would take the machine's memory.
	if p.Width*p.Height > MaxDecodePixels {
		return nil, ErrTooManyPixels
	}
	stored, err := decodeRGBA(p.data)
	if err != nil {
		return nil, err
	}
	return p.Orientation.turn(stored), nil
}

// SendMIME is the format p is encoded in to be sent: a PNG for a picture
// without loss, and a JPEG for one with it.
func (p Picture) SendMIME() string {
	if p.Format.MIME == MIMEPNG || p.Format.MIME == MIMEGIF {
		return MIMEPNG
	}
	return MIMEJPEG
}

// decodeRGBA decodes data into an RGBA image whose bounds start at 0, 0. What
// is clear in it is white, as on a page: a JPEG has no clear pixels, and
// without a ground of their own they count as black.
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

// PartOf returns the part r of img, which shares its pixels.
func PartOf(img *image.RGBA, r image.Rectangle) *image.RGBA {
	r = r.Intersect(img.Rect)
	if r.Empty() {
		return &image.RGBA{}
	}
	return &image.RGBA{Pix: img.Pix[img.PixOffset(r.Min.X, r.Min.Y):], Stride: img.Stride, Rect: r}
}
