// Package picture makes the file of an image one that a model reads: it tells
// what the file is, turns it upright, shrinks it to the limits of the model and
// drops what a camera wrote beside the pixels. The view tool sends an image by
// it, and the harness fits by it what a tool of somebody else brings.
package picture

import (
	"bytes"
	"cmp"
	"image"
	_ "image/gif" // the first frame of a GIF is sent
	"image/jpeg"
	"image/png"
	"math"
	"net/http"
)

const (
	// MaxResultBytes is the most bytes the images of one result take. The
	// runtime keeps a result in one Message of at most 4 MiB, which holds each
	// image once, in base64: 4 bytes of the Message for every 3.
	MaxResultBytes = 3_000_000
	// jpegQuality is the quality an image is encoded at as a JPEG, and
	// jpegLowQuality the one for an image that takes too many bytes at the
	// first.
	jpegQuality    = 85
	jpegLowQuality = 70
	// HeadBytes is the head of a file that tells what it is.
	HeadBytes = 512
	// defaultEdge and defaultPixels are the limits of a model that states none:
	// the largest image the common providers read in full.
	defaultEdge   = 1568
	defaultPixels = 1_150_000
)

// The MIME types of the images a model takes.
const (
	MIMEPNG  = "image/png"
	MIMEJPEG = "image/jpeg"
	MIMEGIF  = "image/gif"
	MIMEWebP = "image/webp"
)

// Format is what the head of a file says it is: an image a model takes, with
// its MIME type; one to convert first (Foreign); or neither.
type Format struct {
	MIME    string
	Name    string
	Foreign bool
}

// formatNames are the names of the formats a model takes.
var formatNames = map[string]string{MIMEPNG: "PNG", MIMEJPEG: "JPEG", MIMEGIF: "GIF", MIMEWebP: "WebP"}

// FormatOf is the format of the MIME type, which is that of an image a model takes.
func FormatOf(mime string) Format { return Format{MIME: mime, Name: formatNames[mime]} }

// Sniff tells the format of an image from the head of its file.
func Sniff(head []byte) Format {
	mime := http.DetectContentType(head)
	if _, ok := formatNames[mime]; ok {
		return FormatOf(mime)
	}
	// [IMPORTANT] a text file holds no NUL byte, so one that starts like BMP ("BM...") by chance is not taken for an image.
	if bytes.IndexByte(head, 0) < 0 {
		return Format{}
	}
	if name := foreignFormat(head); name != "" {
		return Format{Name: name, Foreign: true}
	}
	return Format{}
}

// heifBrandEnd is where the major brand of a HEIF file ends.
const heifBrandEnd = 12

// foreignFormat names the image format of head that no model takes, or "".
func foreignFormat(head []byte) string {
	switch {
	case len(head) >= heifBrandEnd && string(head[4:8]) == "ftyp" && isHEIFBrand(string(head[8:heifBrandEnd])):
		return "HEIC"
	case bytes.HasPrefix(head, []byte("II*\x00")), bytes.HasPrefix(head, []byte("MM\x00*")):
		return "TIFF"
	case bytes.HasPrefix(head, []byte("BM")):
		return "BMP"
	}
	return ""
}

// isHEIFBrand reports whether brand is the major brand of a HEIC or HEIF file.
func isHEIFBrand(brand string) bool {
	switch brand {
	case "heic", "heix", "hevc", "hevx", "heim", "heis", "mif1", "msf1":
		return true
	}
	return false
}

// Limits are the longest edge and the most pixels of an image a model reads in
// full, and the most bytes the images of one result take.
type Limits struct{ Edge, Pixels, Bytes int }

// LimitsOf returns the limits of a model, the defaults for those it does not
// state.
func LimitsOf(edge, pixels int) Limits {
	return Limits{Edge: cmp.Or(edge, defaultEdge), Pixels: cmp.Or(pixels, defaultPixels), Bytes: MaxResultBytes}
}

// Fits reports whether a width×height image is within l.
func (l Limits) Fits(width, height int) bool {
	return max(width, height) <= l.Edge && width*height <= l.Pixels
}

// Fit returns the size of a width×height image shrunk to fit l, its shape kept,
// or its own size when it fits.
func (l Limits) Fit(width, height int) (fitWidth, fitHeight int) {
	if l.Fits(width, height) {
		return width, height
	}
	long := max(width, height)
	byEdge := float64(l.Edge) / float64(long)
	byPixels := math.Sqrt(float64(l.Pixels) / float64(width*height))
	if byEdge <= byPixels {
		return max(1, width*l.Edge/long), max(1, height*l.Edge/long)
	}
	w, h := max(1, int(float64(width)*byPixels)), max(1, int(float64(height)*byPixels))
	for w*h > l.Pixels {
		if w >= h {
			w--
		} else {
			h--
		}
	}
	return w, h
}

// encodeImage encodes img as mime, a PNG, or a JPEG at quality.
func encodeImage(img image.Image, mime string, quality int) ([]byte, error) {
	var out bytes.Buffer
	if mime == MIMEPNG {
		err := png.Encode(&out, img)
		return out.Bytes(), err
	}
	err := jpeg.Encode(&out, img, &jpeg.Options{Quality: quality})
	return out.Bytes(), err
}

// EncodeWithin encodes img as mime, and when that takes more than budget bytes,
// as a JPEG, at the usual quality and then at the lower one: a photograph saved
// as a PNG takes 5 times the bytes of its JPEG. It returns the first that fits,
// or the last when none does, with its MIME type.
func EncodeWithin(img image.Image, mime string, budget int) ([]byte, string, error) {
	data, err := encodeImage(img, mime, jpegQuality)
	if err == nil && len(data) > budget && mime != MIMEJPEG {
		mime = MIMEJPEG
		data, err = encodeImage(img, mime, jpegQuality)
	}
	if err == nil && len(data) > budget {
		data, err = encodeImage(img, mime, jpegLowQuality)
	}
	return data, mime, err
}
