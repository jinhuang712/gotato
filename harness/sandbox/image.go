package sandbox

import (
	"bytes"
	"cmp"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif" // view decodes a GIF to send its first frame
	"image/jpeg"
	"image/png"
	"math"
	"net/http"
)

const (
	// maxImageBytes is the most bytes of one encoded image view sends.
	maxImageBytes = 3584 * 1024
	// maxDecodePixels is the most pixels of an image view decodes: 4 bytes
	// each in memory, and a copy to turn it upright.
	maxDecodePixels = 100_000_000
	// imageJPEGQuality is the quality an image view encodes as a JPEG is
	// encoded at.
	imageJPEGQuality = 85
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
// reads in full.
type imageLimits struct{ edge, pixels int }

// limitsOf returns the limits of a model, the defaults for those it does not
// state.
func limitsOf(edge, pixels int) imageLimits {
	return imageLimits{edge: cmp.Or(edge, defaultImageEdge), pixels: cmp.Or(pixels, defaultImagePixels)}
}

// fits reports whether a width×height image is within l.
func (l imageLimits) fits(width, height int) bool {
	return max(width, height) <= l.edge && width*height <= l.pixels
}

// fit returns the size of a width×height image shrunk to fit l, its shape
// kept, or its own size when it fits.
func (l imageLimits) fit(width, height int) (int, int) {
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

// zoom returns how many times a width×height image is enlarged when a call
// asks for times: the most, up to times, that still fits l, and at least 1.
func (l imageLimits) zoom(width, height, times int) int {
	if times <= 1 || width <= 0 || height <= 0 {
		return 1
	}
	byPixels := int(math.Sqrt(float64(l.pixels) / float64(width*height)))
	return max(1, min(times, l.edge/max(width, height), byPixels))
}

// enlarge returns src with each pixel repeated times across and down, so
// print stays as sharp as it is stored.
func enlarge(src *image.RGBA, times int) *image.RGBA {
	b := src.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx()*times, b.Dy()*times))
	for y := range out.Rect.Dy() {
		row := out.Pix[out.PixOffset(0, y):][:out.Stride]
		if y%times != 0 {
			copy(row, out.Pix[out.PixOffset(0, y-1):][:out.Stride])
			continue
		}
		from := src.Pix[src.PixOffset(b.Min.X, b.Min.Y+y/times):]
		for x := range out.Rect.Dx() {
			copy(row[x*4:][:4], from[x/times*4:][:4])
		}
	}
	return out
}

// decodeRGBA decodes data into an RGBA image whose bounds start at 0, 0.
func decodeRGBA(data []byte) (*image.RGBA, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	out := image.NewRGBA(image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()))
	draw.Draw(out, out.Bounds(), src, src.Bounds().Min, draw.Src)
	return out, nil
}

// encodeImage encodes img as mime, a PNG or a JPEG.
func encodeImage(img image.Image, mime string) ([]byte, error) {
	var out bytes.Buffer
	if mime == mimePNG {
		err := png.Encode(&out, img)
		return out.Bytes(), err
	}
	err := jpeg.Encode(&out, img, &jpeg.Options{Quality: imageJPEGQuality})
	return out.Bytes(), err
}

// span is the source rows or columns, lo to hi-1, one target pixel averages.
type span struct{ lo, hi int }

// spans divides n source pixels, from first, among m target pixels.
func spans(first, n, m int) []span {
	out := make([]span, m)
	for i := range out {
		lo := i * n / m
		out[i] = span{first + lo, first + max((i+1)*n/m, lo+1)}
	}
	return out
}

// shrink returns src shrunk to width×height, each target pixel the average of
// the source pixels it covers, or src itself when it has that size.
func shrink(src *image.RGBA, width, height int) *image.RGBA {
	b := src.Bounds()
	if b.Dx() == width && b.Dy() == height {
		return src
	}
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	columns := spans(b.Min.X, b.Dx(), width)
	for y, rows := range spans(b.Min.Y, b.Dy(), height) {
		for x, cols := range columns {
			averageBox(src, out, image.Pt(x, y), cols, rows)
		}
	}
	return out
}

// averageBox sets pixel at of out to the average of the box of in that cols
// and rows cover.
func averageBox(in, out *image.RGBA, at image.Point, cols, rows span) {
	var sum [4]int
	for sy := rows.lo; sy < rows.hi; sy++ {
		row := in.Pix[in.PixOffset(cols.lo, sy):]
		for i := range (cols.hi - cols.lo) * 4 {
			sum[i%4] += int(row[i])
		}
	}
	n := (cols.hi - cols.lo) * (rows.hi - rows.lo)
	o := out.PixOffset(at.X, at.Y)
	for c := range sum {
		out.Pix[o+c] = uint8(sum[c] / n)
	}
}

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
func (o orientation) upright(w, h int) (int, int) {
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

// describeSize is "W×H".
func describeSize(width, height int) string { return fmt.Sprintf("%d×%d", width, height) }
