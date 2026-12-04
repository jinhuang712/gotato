package sandbox

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif" // view decodes a GIF to send its first frame
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"

	"github.com/jinhuang712/gotato/harness/contract"
)

const (
	// maxResultImageBytes is the most bytes the images of one result take. The
	// runtime keeps a result in one Message of at most 4 MiB, which holds
	// each image twice, in base64: 8 bytes of the Message for every 3.
	maxResultImageBytes = 1_500_000
	// maxDecodePixels is the most pixels of an image view decodes: 4 bytes
	// each in memory, and a copy to turn it upright.
	maxDecodePixels = 100_000_000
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

// zoom returns the ratio a width×height image is enlarged by when a call asks
// for ratio: the largest, up to ratio, that still fits l, and at least 1.
func (l imageLimits) zoom(width, height int, ratio float64) float64 {
	if ratio <= 1 || width <= 0 || height <= 0 {
		return 1
	}
	byEdge := float64(l.edge) / float64(max(width, height))
	byPixels := math.Sqrt(float64(l.pixels) / float64(width*height))
	return max(1, min(ratio, byEdge, byPixels))
}

// sent returns the size a width×height part of an image is sent at: shrunk to
// fit l, then enlarged by ratio as far as l allows.
func (l imageLimits) sent(width, height int, ratio float64) (int, int) {
	w, h := l.fit(width, height)
	if by := l.zoom(w, h, ratio); by > 1 {
		return int(float64(w) * by), int(float64(h) * by)
	}
	return w, h
}

// planShots is what a call would send of areas, measured and not encoded:
// the answer of a call that inspects.
func planShots(areas []image.Rectangle, l imageLimits, zoom float64) []shot {
	shots := make([]shot, len(areas))
	for i, a := range areas {
		width, height := l.sent(a.Dx(), a.Dy(), zoom)
		shots[i] = shot{area: a, width: width, height: height}
	}
	return shots
}

// describeInspected is the last line of the answer of a call that inspects:
// that nothing was sent, and the tokens the images would cost.
func describeInspected(shots []shot) string {
	pixels := 0
	for _, s := range shots {
		pixels += s.width * s.height
	}
	return fmt.Sprintf("\nInspected: no image was sent. Without inspect, this call sends the above, about %d tokens.",
		pixels/pixelsPerToken)
}

// describeSent says the size a part areaWidth pixels wide was sent at, and
// its scale: the pixels sent for each pixel of the image.
func describeSent(areaWidth, width, height int) string {
	return fmt.Sprintf("sent at %s (scale %.3g)", describeSize(width, height), float64(width)/float64(max(1, areaWidth)))
}

// tap is where a target pixel lies in the source, along one axis: between the
// pixels lo and hi, the share toward of the way from lo to hi.
type tap struct {
	lo, hi int
	toward float64
}

// taps places m target pixels over n source pixels, from first.
func taps(first, n, m int) []tap {
	out := make([]tap, m)
	for i := range out {
		at := min(max((float64(i)+0.5)*float64(n)/float64(m)-0.5, 0), float64(n-1))
		lo := int(at)
		out[i] = tap{lo: first + lo, hi: first + min(lo+1, n-1), toward: at - float64(lo)}
	}
	return out
}

// enlarge returns src enlarged to width×height, each target pixel a blend of
// the 4 source pixels around it.
func enlarge(src *image.RGBA, width, height int) *image.RGBA {
	b := src.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	columns := taps(b.Min.X, b.Dx(), width)
	for y, row := range taps(b.Min.Y, b.Dy(), height) {
		for x, col := range columns {
			upper := [2]int{src.PixOffset(col.lo, row.lo), src.PixOffset(col.hi, row.lo)}
			lower := [2]int{src.PixOffset(col.lo, row.hi), src.PixOffset(col.hi, row.hi)}
			o := out.PixOffset(x, y)
			for c := range 4 {
				top := between(src.Pix[upper[0]+c], src.Pix[upper[1]+c], col.toward)
				bottom := between(src.Pix[lower[0]+c], src.Pix[lower[1]+c], col.toward)
				out.Pix[o+c] = uint8(top + (bottom-top)*row.toward + 0.5)
			}
		}
	}
	return out
}

// between is the value the share toward of the way from a to b.
func between(a, b uint8, toward float64) float64 {
	return float64(a) + (float64(b)-float64(a))*toward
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

// describeTooManyBytes says why s, one of the images of a call on path, is
// not sent: it takes more than the budget bytes each of them has.
func describeTooManyBytes(path string, s shot, budget, images int) string {
	holds := fmt.Sprintf("the %d a result holds", budget)
	if images > 1 {
		holds += fmt.Sprintf(" for each of its %d images", images)
	}
	return fmt.Sprintf("%s is %d bytes as sent at %s, even as a JPEG, over %s. "+
		"View a smaller region of it, or shrink it with bash into $%s and view that.",
		path, len(s.data), describeSize(s.width, s.height), holds, contract.ScratchpadEnv)
}

// readHead returns the first headBytes of the file at path, or all of a
// shorter one.
func readHead(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, headBytes)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	return head[:n], nil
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
