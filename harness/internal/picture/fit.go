package picture

import (
	"errors"
	"fmt"
	"math"
)

// mostUnreadEdge is the most pixels, along either side, of an image that is
// sent as it is though nobody could make it smaller. Anthropic asks for no more
// of each image of a request that holds many.
const mostUnreadEdge = 3000

const (
	// shrinkTries is how often an image that takes too many bytes is encoded
	// again with fewer pixels. The second try nearly always fits.
	shrinkTries = 4
	// shrinkAim is the part of the bytes there are that a try aims at: a
	// smaller image takes more bytes for each pixel, so one that aims at all
	// would stay a little over it each time.
	shrinkAim = 0.9
)

var errNoType = errors.New("it is not a PNG, JPEG, GIF or WebP")

// FitTo returns data, the file of an image, as a model held to l takes it, with
// its MIME type: without its metadata when the model reads it as it is, and made
// smaller when it does not. One whose pixels cannot be decoded, such as those of
// a WebP, stays as it is while it is small.
//
// [LIVENESS] a provider refuses the request that holds an image it cannot read or finds too large, and every request that follows holds it too.
func FitTo(l Limits, data []byte) (fitted []byte, mime string, err error) {
	format := Sniff(data[:min(len(data), HeadBytes)])
	if format.MIME == "" {
		return nil, "", errNoType
	}
	pic, err := Of(data, format)
	if err != nil {
		return nil, "", fmt.Errorf("the %s cannot be read: %w", format.Name, err)
	}
	if own, ok := pic.AsIs(l); ok {
		return own, format.MIME, nil
	}
	fitted, mime, err = pic.shrunk(l)
	small := len(data) <= l.Bytes && max(pic.Width, pic.Height) <= mostUnreadEdge
	switch {
	case err == nil && len(fitted) <= l.Bytes:
		return fitted, mime, nil
	case small:
		return data, format.MIME, nil
	case err == nil:
		return nil, "", fmt.Errorf("it is %d bytes, and the smallest JPEG made of it takes %d, more than the %d there is room for", len(data), len(fitted), l.Bytes)
	case len(data) > l.Bytes:
		return nil, "", fmt.Errorf("it is %d bytes and cannot be made smaller: %w", len(data), err)
	}
	return nil, "", fmt.Errorf("it is %d×%d pixels and cannot be made smaller: %w", pic.Width, pic.Height, err)
}

// shrunk returns p upright and within the pixels of l, with its MIME type: in
// its full size there when that takes no more than the bytes of l, and else
// with fewer pixels. What it returns is still too large when no try was small
// enough.
func (p Picture) shrunk(l Limits) (data []byte, mime string, err error) {
	img, err := p.Decode()
	if err != nil {
		return nil, "", err
	}
	width, height := l.Fit(p.Width, p.Height)
	data, mime, err = EncodeWithin(Shrink(img, width, height), p.SendMIME(), l.Bytes)
	for try := 0; err == nil && len(data) > l.Bytes && try < shrinkTries; try++ {
		// The bytes go by the pixels, and those by the square of an edge.
		by := math.Sqrt(shrinkAim * float64(l.Bytes) / float64(len(data)))
		width, height = max(1, int(float64(width)*by)), max(1, int(float64(height)*by))
		data, mime, err = EncodeWithin(Shrink(img, width, height), mime, l.Bytes)
	}
	return data, mime, err
}
