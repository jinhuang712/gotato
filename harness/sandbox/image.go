package sandbox

import (
	"bytes"
	"cmp"
	"image"
	_ "image/gif" // view decodes a GIF to send its first frame
	"image/jpeg"
	"image/png"
	"math"
	"net/http"
)

const (
	// maxResultImageBytes is the most bytes the images of one result take. The
	// runtime keeps a result in one Message of at most 4 MiB, which holds
	// each image once, in base64: 4 bytes of the Message for every 3.
	maxResultImageBytes = 3_000_000
	// imageJPEGQuality is the quality an image view encodes as a JPEG is
	// encoded at, and imageJPEGLowQuality the one it falls back to for an
	// image that takes too many bytes at the first.
	imageJPEGQuality    = 85
	imageJPEGLowQuality = 70
	// headBytes is the head of a file view reads to tell what it is.
	headBytes = 512
	// defaultImageEdge and defaultImagePixels are the limits of a model that
	// states none: the largest image the common providers read in full.
	defaultImageEdge   = 1568
	defaultImagePixels = 1_150_000
)

// The MIME types of the images view sends.
const (
	mimePNG  = "image/png"
	mimeJPEG = "image/jpeg"
	mimeGIF  = "image/gif"
	mimeWebP = "image/webp"
)

// imageFormat is what the head of a file says it is: an image a model takes,
// with its MIME type; one view converts first (foreign); or neither.
type imageFormat struct {
	mime    string
	name    string
	foreign bool
}

// imageFormatNames are the names view gives the formats a model takes.
var imageFormatNames = map[string]string{mimePNG: "PNG", mimeJPEG: "JPEG", mimeGIF: "GIF", mimeWebP: "WebP"}

// sniffImage tells the format of an image from the head of its file.
func sniffImage(head []byte) imageFormat {
	mime := http.DetectContentType(head)
	if name, ok := imageFormatNames[mime]; ok {
		return imageFormat{mime: mime, name: name}
	}
	// [IMPORTANT] a text file holds no NUL byte, so one that starts like BMP ("BM...") by chance is not taken for an image.
	if bytes.IndexByte(head, 0) < 0 {
		return imageFormat{}
	}
	if name := foreignImageFormat(head); name != "" {
		return imageFormat{name: name, foreign: true}
	}
	return imageFormat{}
}

// heifBrandEnd is where the major brand of a HEIF file ends.
const heifBrandEnd = 12

// foreignImageFormat names the image format of head that view converts
// before it sends it, or "".
func foreignImageFormat(head []byte) string {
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

// imageLimits are the longest edge and the most pixels of an image a model
// reads in full, and the most bytes the images of one result take.
type imageLimits struct{ edge, pixels, bytes int }

// limitsOf returns the limits of a model, the defaults for those it does not
// state.
func limitsOf(edge, pixels int) imageLimits {
	return imageLimits{edge: cmp.Or(edge, defaultImageEdge), pixels: cmp.Or(pixels, defaultImagePixels), bytes: maxResultImageBytes}
}

// fits reports whether a width×height image is within l.
func (l imageLimits) fits(width, height int) bool {
	return max(width, height) <= l.edge && width*height <= l.pixels
}

// fit returns the size of a width×height image shrunk to fit l, its shape
// kept, or its own size when it fits.
func (l imageLimits) fit(width, height int) (fitWidth, fitHeight int) {
	if l.fits(width, height) {
		return width, height
	}
	long := max(width, height)
	byEdge := float64(l.edge) / float64(long)
	byPixels := math.Sqrt(float64(l.pixels) / float64(width*height))
	if byEdge <= byPixels {
		return max(1, width*l.edge/long), max(1, height*l.edge/long)
	}
	w, h := max(1, int(float64(width)*byPixels)), max(1, int(float64(height)*byPixels))
	for w*h > l.pixels {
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
	if mime == mimePNG {
		err := png.Encode(&out, img)
		return out.Bytes(), err
	}
	err := jpeg.Encode(&out, img, &jpeg.Options{Quality: quality})
	return out.Bytes(), err
}

// encodeWithin encodes img as mime, and when that takes more than budget
// bytes, as a JPEG, at the quality view sends at and then at the lower one:
// a photograph saved as a PNG takes 5 times the bytes of its JPEG. It returns
// the first that fits, or the last when none does, with its MIME type.
func encodeWithin(img image.Image, mime string, budget int) ([]byte, string, error) {
	data, err := encodeImage(img, mime, imageJPEGQuality)
	if err == nil && len(data) > budget && mime != mimeJPEG {
		mime = mimeJPEG
		data, err = encodeImage(img, mime, imageJPEGQuality)
	}
	if err == nil && len(data) > budget {
		data, err = encodeImage(img, mime, imageJPEGLowQuality)
	}
	return data, mime, err
}

// encodeArea is the first image of a call: part, shrunk to fit l when it
// does not, or enlarged factor times, and encoded as mime, or as a JPEG when
// that takes more than the bytes of l.
func encodeArea(part *image.RGBA, factor int, mime string, l imageLimits) (shot, error) {
	area := part.Bounds()
	width, height := l.fit(area.Dx(), area.Dy())
	if factor > 1 {
		width, height = area.Dx()*factor, area.Dy()*factor
		part = enlarge(part, width, height)
	} else {
		part = shrink(part, width, height)
	}
	data, sent, err := encodeWithin(part, mime, l.bytes)
	return shot{area: area, width: width, height: height, mime: sent, data: data}, err
}
