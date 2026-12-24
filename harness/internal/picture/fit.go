package picture

import (
	"errors"
	"fmt"
)

// mostUnreadEdge is the most pixels, along either side, of an image that is
// sent as it is though nobody could make it smaller. Anthropic asks for no more
// of each image of a request that holds many.
const mostUnreadEdge = 3000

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
	switch {
	case err == nil:
		return fitted, mime, nil
	case len(data) > l.Bytes:
		return nil, "", fmt.Errorf("it is %d bytes and cannot be made smaller: %w", len(data), err)
	case max(pic.Width, pic.Height) > mostUnreadEdge:
		return nil, "", fmt.Errorf("it is %d×%d pixels and cannot be made smaller: %w", pic.Width, pic.Height, err)
	}
	return data, format.MIME, nil
}

// shrunk returns p upright, no larger than l, with its MIME type.
func (p Picture) shrunk(l Limits) (data []byte, mime string, err error) {
	img, err := p.Decode()
	if err != nil {
		return nil, "", err
	}
	width, height := l.Fit(p.Width, p.Height)
	data, mime, err = EncodeWithin(Shrink(img, width, height), p.SendMIME(), l.Bytes)
	if err == nil && len(data) > l.Bytes {
		err = fmt.Errorf("a JPEG of %d×%d pixels takes %d bytes, more than the %d a result holds", width, height, len(data), l.Bytes)
	}
	return data, mime, err
}
