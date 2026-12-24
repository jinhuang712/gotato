package picture

import (
	"bytes"
	"image"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/internal/picture/picturetest"
)

// webpOf is the head of a WebP that states a size and holds no pixels.
func webpOf(width, height int) []byte {
	size := func(n int) []byte { return []byte{byte(n - 1), byte((n - 1) >> 8), byte((n - 1) >> 16)} }
	return bytes.Join([][]byte{[]byte("RIFF\x16\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00"), size(width), size(height)}, nil)
}

// A picture that a model reads as it is stays, by the type its bytes state, and
// one past its limits is made smaller.
func TestFitTo(t *testing.T) {
	small := picturetest.PNG(t, picturetest.Gradient(30, 20))
	for name, c := range map[string]struct {
		data []byte
		l    Limits
		size image.Point
		mime string
	}{
		"small":          {small, LimitsOf(0, 0), image.Pt(30, 20), MIMEPNG},
		"high":           {picturetest.PNG(t, picturetest.Gradient(100, 9000)), LimitsOf(0, 0), image.Pt(17, 1568), MIMEPNG},
		"too many bytes": {picturetest.PNG(t, picturetest.Noise(500, 400)), Limits{Edge: 1568, Pixels: 1_150_000, Bytes: 300_000}, image.Pt(500, 400), MIMEJPEG},
	} {
		got, mime, err := FitTo(c.l, c.data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		pic, err := Of(got, Sniff(got))
		if err != nil || mime != c.mime || pic.Format.MIME != mime || image.Pt(pic.Width, pic.Height) != c.size || len(got) > c.l.Bytes {
			t.Errorf("%s: %d bytes of %s, %d×%d, %v, want %s of %v", name, len(got), mime, pic.Width, pic.Height, err, c.mime, c.size)
		}
	}
}

// A picture whose pixels cannot be decoded stays as it is when it is small. One
// that is large, or that no model reads, is refused with the reason.
func TestFitToAPictureItCannotDecode(t *testing.T) {
	l := LimitsOf(0, 0)
	for name, c := range map[string]struct {
		data []byte
		why  string
	}{
		"a WebP":           {webpOf(2000, 1800), ""},
		"a high WebP":      {webpOf(1200, 9000), "it is 1200×9000 pixels and cannot be made smaller: image: unknown format"},
		"a large WebP":     {append(webpOf(2000, 1800), make([]byte, l.Bytes)...), "bytes and cannot be made smaller: image: unknown format"},
		"another format":   {[]byte("II*\x00 a TIFF"), "it is not a PNG, JPEG, GIF or WebP"},
		"a drawing":        {[]byte("<svg/>"), "it is not a PNG, JPEG, GIF or WebP"},
		"a PNG cut in two": {picturetest.PNG(t, picturetest.Gradient(30, 20))[:20], "the PNG cannot be read: "},
	} {
		got, mime, err := FitTo(l, c.data)
		if c.why == "" {
			if err != nil || mime != MIMEWebP || !bytes.Equal(got, c.data) {
				t.Errorf("%s: %d bytes of %q, %v, want it as it is", name, len(got), mime, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: %v, want %q", name, err, c.why)
		}
	}
}
