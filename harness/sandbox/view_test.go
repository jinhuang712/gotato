package sandbox

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// gradient is a width×height image whose red is x and green is y, mod 256.
func gradient(width, height int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), 0, 255})
		}
	}
	return img
}

// encodePNG encodes img as a PNG.
func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// encodeJPEG encodes img as a JPEG with segments put right after its SOI.
func encodeJPEG(t *testing.T, img image.Image, segments ...[]byte) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	data := out.Bytes()
	return append(append(data[:2:2], bytes.Join(segments, nil)...), data[2:]...)
}

// jpegSegmentOf is a JPEG segment of marker with body.
func jpegSegmentOf(marker byte, body []byte) []byte {
	seg := []byte{0xFF, marker, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(body)+2))
	return append(seg, body...)
}

// exifOf is an Exif APP1 segment whose IFD0 holds entries, each a tag and
// a SHORT value, big-endian.
func exifOf(entries map[uint16]uint16) []byte {
	tiff := []byte("MM\x00\x2a\x00\x00\x00\x08")
	tiff = binary.BigEndian.AppendUint16(tiff, uint16(len(entries)))
	for tag, value := range entries {
		tiff = binary.BigEndian.AppendUint16(tiff, tag)
		tiff = binary.BigEndian.AppendUint16(tiff, 3) // SHORT
		tiff = binary.BigEndian.AppendUint32(tiff, 1)
		tiff = binary.BigEndian.AppendUint16(tiff, value)
		tiff = append(tiff, 0, 0)
	}
	tiff = append(tiff, 0, 0, 0, 0) // no next IFD
	return jpegSegmentOf(jpegAPP1, append([]byte("Exif\x00\x00"), tiff...))
}

// pngChunk is a PNG chunk of kind with data.
func pngChunk(kind string, data []byte) []byte {
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	chunk = append(append(chunk, kind...), data...)
	return binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
}

// withPNGChunk puts chunk into a PNG right after its IHDR chunk.
func withPNGChunk(data, chunk []byte) []byte {
	const afterIHDR = 8 + 8 + 13 + 4
	return append(append(bytes.Clone(data[:afterIHDR]), chunk...), data[afterIHDR:]...)
}

// view calls the view tool of s, held to limits, with args.
func view(t *testing.T, s *Sandbox, limits imageLimits, args contract.ViewArgs) models.ToolResult {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	use := models.ToolUse{SessionID: testSession, CallID: "c1", ToolID: contract.ToolView, Arguments: raw}
	tool := viewTool{s: s, limits: limitsOf(limits.edge, limits.pixels)}
	if limits.bytes > 0 {
		tool.limits.bytes = limits.bytes
	}
	r, err := tool.Execute(context.Background(), use, nil)
	if err != nil {
		t.Fatalf("view: %v", err)
	}
	return r
}

// images returns the image parts of r, decoded, after checking r is ok.
func images(t *testing.T, r models.ToolResult) []image.Image {
	t.Helper()
	wantStatus(t, r, models.ToolResultStatusOK)
	if r.Content[0].Kind != models.ContentKindText {
		t.Fatalf("first part is %s, want text", r.Content[0].Kind)
	}
	var out []image.Image
	for _, part := range r.Content[1:] {
		img, _, err := image.Decode(bytes.NewReader(part.Data))
		if err != nil {
			t.Fatalf("decode a %s part: %v", part.MIMEType, err)
		}
		out = append(out, img)
	}
	return out
}

// writeImage writes data as name in ws.
func writeImage(t *testing.T, ws, name string, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(ws, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// A small PNG goes as it is, without its text chunks.
func TestViewSmallPNGWithoutMetadata(t *testing.T) {
	s, ws := newTestSandbox(t)
	clean := encodePNG(t, gradient(10, 6))
	writeImage(t, ws, "small.png", withPNGChunk(clean, pngChunk("tEXt", []byte("Author\x00someone"))))
	r := view(t, s, limitsOf(0, 0), contract.ViewArgs{Path: "small.png"})
	images(t, r)
	if r.Content[1].MIMEType != mimePNG || !bytes.Equal(r.Content[1].Data, clean) {
		t.Fatalf("sent %s of %d bytes, want the PNG without its tEXt chunk", r.Content[1].MIMEType, len(r.Content[1].Data))
	}
	wantContains(t, r, "small.png: PNG, 10×6 pixels.", "Image 1, the whole image: x=0 y=0 width=10 height=6, sent at 10×6 (scale 1).")
	if r.Metadata[contract.MetaPath] != filepath.Join(ws, "small.png") {
		t.Fatalf("metadata = %v", r.Metadata)
	}
}

// A JPEG of EXIF orientation 6 is sent turned upright: its left half on top.
func TestViewTurnsJPEGUpright(t *testing.T) {
	s, ws := newTestSandbox(t)
	stored := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := range 20 {
		for x := range 40 {
			stored.SetRGBA(x, y, color.RGBA{R: uint8(255 * (1 - x/20)), B: uint8(255 * (x / 20)), A: 255})
		}
	}
	writeImage(t, ws, "turned.jpg", encodeJPEG(t, stored, exifOf(map[uint16]uint16{tiffTagOrientation: 6})))
	r := view(t, s, limitsOf(0, 0), contract.ViewArgs{Path: "turned.jpg"})
	img := images(t, r)[0]
	if b := img.Bounds(); b.Dx() != 20 || b.Dy() != 40 {
		t.Fatalf("sent %v, want 20×40", b)
	}
	top, _, _, _ := img.At(10, 5).RGBA()
	bottom, _, _, _ := img.At(10, 35).RGBA()
	if top < 0xc000 || bottom > 0x4000 {
		t.Fatalf("red on top = %#x, at the bottom = %#x; want the stored left half on top", top, bottom)
	}
	wantContains(t, r, "turned.jpg: JPEG, 20×40 pixels, turned upright by its EXIF orientation 6.")
	if _, ok := sendsSegment(t, r.Content[1].Data, jpegAPP1); ok {
		t.Fatal("the sent JPEG still has an APP1 segment")
	}
}

// sendsSegment reports whether a JPEG has a segment of marker.
func sendsSegment(t *testing.T, data []byte, marker byte) (jpegSegment, bool) {
	t.Helper()
	segments, _, ok := jpegSegments(data)
	if !ok {
		t.Fatal("the sent JPEG cannot be walked")
	}
	for _, seg := range segments {
		if seg.marker == marker {
			return seg, true
		}
	}
	return jpegSegment{}, false
}

// A JPEG whose Exif holds GPS goes as it is stored, without its Exif and
// comment, and with its ICC profile.
func TestViewDropsJPEGExif(t *testing.T) {
	s, ws := newTestSandbox(t)
	const gpsIFD = 0x8825
	icc := jpegSegmentOf(jpegAPP2, []byte("ICC_PROFILE\x00\x01\x01profile"))
	data := encodeJPEG(t, gradient(30, 20), exifOf(map[uint16]uint16{gpsIFD: 26}), icc, jpegSegmentOf(jpegCOM, []byte("shot at home")))
	writeImage(t, ws, "gps.jpg", data)
	r := view(t, s, limitsOf(0, 0), contract.ViewArgs{Path: "gps.jpg"})
	images(t, r)
	sent := r.Content[1].Data
	if _, ok := sendsSegment(t, sent, jpegAPP1); ok || bytes.Contains(sent, []byte("Exif")) || bytes.Contains(sent, []byte("shot at home")) {
		t.Fatal("the sent JPEG still has its Exif or its comment")
	}
	if _, ok := sendsSegment(t, sent, jpegAPP2); !ok {
		t.Fatal("the sent JPEG lost its ICC profile")
	}
	if len(sent) != len(data)-len(exifOf(map[uint16]uint16{gpsIFD: 26}))-len("shot at home")-jpegHeaderLen {
		t.Fatalf("sent %d bytes of %d; want the file less its Exif and comment", len(sent), len(data))
	}
}

// A region is cut in the image's own pixels and sent at full scale.
func TestViewRegion(t *testing.T) {
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "grid.png", encodePNG(t, gradient(100, 80)))
	r := view(t, s, limitsOf(0, 0), contract.ViewArgs{Path: "grid.png", Region: &contract.ViewRegion{X: 10, Y: 20, Width: 30, Height: 40}})
	img := images(t, r)[0]
	red, green, _, _ := img.At(0, 0).RGBA()
	if b := img.Bounds(); b.Dx() != 30 || b.Dy() != 40 || red>>8 != 10 || green>>8 != 20 {
		t.Fatalf("sent %v starting at red %d green %d; want 30×40 from 10, 20", b, red>>8, green>>8)
	}
	wantContains(t, r, "Image 1, the region: x=10 y=20 width=30 height=40, sent at 30×40 (scale 1).")
}

// A region that leaves the image is refused.
func TestViewRegionOutside(t *testing.T) {
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "grid.png", encodePNG(t, gradient(100, 80)))
	r := view(t, s, limitsOf(0, 0), contract.ViewArgs{Path: "grid.png", Region: &contract.ViewRegion{X: 90, Y: 0, Width: 30, Height: 10}})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "is not inside grid.png, which is 100×80 pixels upright")
}

// A zoom enlarges a region by its ratio, a whole number or not, each pixel a
// blend of the pixels of the image around it.
func TestViewZoom(t *testing.T) {
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "grid.png", encodePNG(t, gradient(100, 80)))
	r := view(t, s, limitsOf(0, 0), contract.ViewArgs{Path: "grid.png", Region: &contract.ViewRegion{X: 10, Y: 20, Width: 30, Height: 40}, Zoom: 2.5})
	img := images(t, r)[0]
	// The pixel at 37, 50 lies at 14.5, 19.7 of the region, which is 24.5, 39.7 of the image.
	red, green, _, _ := img.At(37, 50).RGBA()
	if b := img.Bounds(); b.Dx() != 75 || b.Dy() != 100 || red>>8 < 24 || red>>8 > 25 || green>>8 < 39 || green>>8 > 40 {
		t.Fatalf("sent %v with red %d green %d at 37, 50; want 75×100 with the blend of 24.5, 39.7", b, red>>8, green>>8)
	}
	wantContains(t, r, "Image 1, the region: x=10 y=20 width=30 height=40, sent at 75×100 (scale 2.5).")
}

// A zoom past what the model reads in full is held to the most that fits,
// and the text says so.
func TestViewZoomHeldToTheLimits(t *testing.T) {
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "small.png", encodePNG(t, gradient(40, 30)))
	r := view(t, s, imageLimits{edge: 100, pixels: 1_000_000}, contract.ViewArgs{Path: "small.png", Zoom: 8})
	if b := images(t, r)[0].Bounds(); b.Dx() != 100 || b.Dy() != 75 {
		t.Fatalf("sent %v, want 100×75", b)
	}
	wantContains(t, r, "sent at 100×75 (scale 2.5).", "A zoom of 8 would pass your limit")
}

// The description states the limit of its model, and its examples are what a
// call sends under that limit: the two of a region are played here.
func TestViewDescriptionStatesTheLimitAndItsExamplesHold(t *testing.T) {
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "photo.png", encodePNG(t, gradient(1700, 1100)))
	var region contract.ViewRegion
	if err := json.Unmarshal([]byte(exampleRegion), &region); err != nil {
		t.Fatalf("the example's region: %v", err)
	}
	for _, c := range []struct {
		limits       imageLimits
		limit, whole string
	}{
		{limitsOf(0, 0), "1568 pixels on the longer edge, and 1.15 megapixels", "sent at 1313×875 (scale 0.219)"},
		{limitsOf(2576, 3_750_000), "2576 pixels on the longer edge, and 3.75 megapixels", "sent at 2371×1581 (scale 0.395)"},
	} {
		description := viewTool{s: s, limits: c.limits}.Spec().Description
		for _, want := range []string{c.limit, `{"path": "photo.jpg", "inspect": true}` + "\n  -> no image",
			`{"path": "photo.jpg"}` + "\n  -> the whole image, " + c.whole} {
			if !bytes.Contains([]byte(description), []byte(want)) {
				t.Errorf("the description lacks %q:\n%s", want, description)
			}
		}
		for _, zoom := range []float64{0, exampleZoom} {
			r := view(t, s, c.limits, contract.ViewArgs{Path: "photo.png", Region: &region, Zoom: zoom})
			line := "the region, " + describeSent(region.Width, images(t, r)[0].Bounds().Dx(), images(t, r)[0].Bounds().Dy())
			if !bytes.Contains([]byte(description), []byte("-> "+line)) {
				t.Errorf("a call with zoom %g sent %q, which the description's examples lack:\n%s", zoom, line, description)
			}
		}
	}
}

// A call that inspects sends no image: it answers the format, the size, and
// what the same call sends without inspect, in the words of that call.
func TestViewInspect(t *testing.T) {
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "photo.jpg", encodeJPEG(t, gradient(4032, 3024)))
	limits := imageLimits{edge: 2576, pixels: 3_750_000}
	region := &contract.ViewRegion{X: 3500, Y: 2850, Width: 500, Height: 120}
	for _, c := range []struct {
		args contract.ViewArgs
		want string
	}{
		{contract.ViewArgs{Path: "photo.jpg"}, `photo.jpg: JPEG, 4032×3024 pixels.
Image 1, the whole image: x=0 y=0 width=4032 height=3024, sent at 2236×1677 (scale 0.555).
Inspected: no image was sent. Without inspect, this call sends the above, about 4999 tokens.`},
		{contract.ViewArgs{Path: "photo.jpg", Region: region, Zoom: 2.5}, `photo.jpg: JPEG, 4032×3024 pixels.
Image 1, the region: x=3500 y=2850 width=500 height=120, sent at 1250×300 (scale 2.5).
Inspected: no image was sent. Without inspect, this call sends the above, about 500 tokens.`},
	} {
		sent := view(t, s, limits, c.args)
		c.args.Inspect = true
		r := view(t, s, limits, c.args)
		wantStatus(t, r, models.ToolResultStatusOK)
		if len(r.Content) != 1 || r.Content[0].Text != c.want {
			t.Errorf("inspect answered %d parts:\n%s\nwant 1 part:\n%s", len(r.Content), r.Content[0].Text, c.want)
		}
		// The call without inspect says the same of what it sends, and sends it.
		if said, _, _ := bytes.Cut([]byte(c.want), []byte("\nInspected")); sent.Content[0].Text != string(said) || len(sent.Content) != 2 {
			t.Errorf("the call without inspect said, in %d parts:\n%s\nwant 2 parts:\n%s", len(sent.Content), sent.Content[0].Text, said)
		}
	}
	tiled := view(t, s, limits, contract.ViewArgs{Path: "photo.jpg", Tiles: true, Inspect: true})
	wantContains(t, tiled, "Image 5, tile 4 of 4: x=1909 y=1432 width=2123 height=1592, sent at 2123×1592 (scale 1).", "about 23025 tokens")
	if len(tiled.Content) != 1 {
		t.Errorf("inspect with tiles answered %d parts, want 1", len(tiled.Content))
	}
	// A region outside the image fails an inspection as it fails a view.
	outside := view(t, s, limits, contract.ViewArgs{Path: "photo.jpg", Inspect: true, Region: &contract.ViewRegion{X: 4000, Y: 0, Width: 100, Height: 100}})
	wantStatus(t, outside, models.ToolResultStatusFailed)
}

// A zoom with tiles is refused.
func TestViewZoomWithTiles(t *testing.T) {
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "grid.png", encodePNG(t, gradient(100, 80)))
	r := view(t, s, limitsOf(0, 0), contract.ViewArgs{Path: "grid.png", Tiles: true, Zoom: 2})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "zoom enlarges one image")
}

// A large image is shrunk to fit both limits, whichever binds.
func TestViewShrinksToTheLimits(t *testing.T) {
	cases := []struct {
		name          string
		limits        imageLimits
		width, height int
	}{
		{"edge", imageLimits{edge: 100, pixels: 1_000_000}, 100, 50},
		{"pixels", imageLimits{edge: 1000, pixels: 6000}, 109, 54},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, ws := newTestSandbox(t)
			writeImage(t, ws, "wide.png", encodePNG(t, gradient(400, 200)))
			r := view(t, s, c.limits, contract.ViewArgs{Path: "wide.png"})
			b := images(t, r)[0].Bounds()
			if b.Dx() != c.width || b.Dy() != c.height || !c.limits.fits(b.Dx(), b.Dy()) {
				t.Fatalf("sent %d×%d, want %d×%d", b.Dx(), b.Dy(), c.width, c.height)
			}
		})
	}
}

// Tiles are an overview, then tiles at full scale within the limits that
// cover the image or region, neighbors sharing a tenth of a tile.
func TestViewTiles(t *testing.T) {
	limits := imageLimits{edge: 200, pixels: 30_000}
	for _, region := range []*contract.ViewRegion{nil, {X: 50, Y: 40, Width: 300, Height: 200}} {
		s, ws := newTestSandbox(t)
		writeImage(t, ws, "big.png", encodePNG(t, gradient(500, 300)))
		r := view(t, s, limits, contract.ViewArgs{Path: "big.png", Region: region, Tiles: true})
		sent := images(t, r)
		area := image.Rect(0, 0, 500, 300)
		if region != nil {
			area = image.Rect(region.X, region.Y, region.X+region.Width, region.Y+region.Height)
		}
		tiles := planTiles(area, limits)
		if len(tiles) < 2 || len(sent) != len(tiles)+1 || !limits.fits(sent[0].Bounds().Dx(), sent[0].Bounds().Dy()) {
			t.Fatalf("sent %d images for %d tiles", len(sent), len(tiles))
		}
		checkTiles(t, area, tiles, limits)
		for i, tile := range tiles {
			red, green, _, _ := sent[i+1].At(0, 0).RGBA()
			if sent[i+1].Bounds().Size() != tile.Size() || red>>8 != uint32(tile.Min.X%256) || green>>8 != uint32(tile.Min.Y%256) {
				t.Fatalf("tile %d sent as %v from %d, %d; want %v", i+1, sent[i+1].Bounds(), red>>8, green>>8, tile)
			}
		}
		wantContains(t, r, "Image 1, overview of the", "Image 2, tile 1 of ")
	}
}

// checkTiles fails when tiles leave area, miss a pixel of it, break a limit,
// or share less than a tenth of a tile with a neighbor.
func checkTiles(t *testing.T, area image.Rectangle, tiles []image.Rectangle, limits imageLimits) {
	t.Helper()
	covered := image.Rectangle{}
	for i, tile := range tiles {
		if !tile.In(area) || !limits.fits(tile.Dx(), tile.Dy()) {
			t.Fatalf("tile %v leaves %v or breaks the limits", tile, area)
		}
		covered = covered.Union(tile)
		if i > 0 && tiles[i-1].Min.Y == tile.Min.Y && tiles[i-1].Max.X-tile.Min.X < tile.Dx()/tileOverlapShare {
			t.Fatalf("tiles %v and %v share less than a tenth", tiles[i-1], tile)
		}
	}
	if covered != area {
		t.Fatalf("tiles cover %v, want %v", covered, area)
	}
}

// A 4032×3024 photo at limits of 2576 and 3,750,000 is an overview and 4
// tiles, and the text gives each place.
func TestViewTilesOfAPhoto(t *testing.T) {
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "photo.jpg", encodeJPEG(t, gradient(4032, 3024)))
	r := view(t, s, imageLimits{edge: 2576, pixels: 3_750_000}, contract.ViewArgs{Path: "photo.jpg", Tiles: true})
	wantStatus(t, r, models.ToolResultStatusOK)
	want := `photo.jpg: JPEG, 4032×3024 pixels.
Image 1, overview of the whole image: x=0 y=0 width=4032 height=3024, sent at 2236×1677 (scale 0.555).
Image 2, tile 1 of 4: x=0 y=0 width=2123 height=1592, sent at 2123×1592 (scale 1).
Image 3, tile 2 of 4: x=1909 y=0 width=2123 height=1592, sent at 2123×1592 (scale 1).
Image 4, tile 3 of 4: x=0 y=1432 width=2123 height=1592, sent at 2123×1592 (scale 1).
Image 5, tile 4 of 4: x=1909 y=1432 width=2123 height=1592, sent at 2123×1592 (scale 1).
Neighboring tiles share a band a tenth of a tile wide.`
	if got := r.Content[0].Text; got != want {
		t.Fatalf("text =\n%s\nwant\n%s", got, want)
	}
}

// An image that would take more than maxTiles tiles is refused.
func TestViewTooManyTiles(t *testing.T) {
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "big.png", encodePNG(t, gradient(500, 500)))
	r := view(t, s, imageLimits{edge: 50, pixels: 2500}, contract.ViewArgs{Path: "big.png", Tiles: true})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "more than 16 tiles")
}

// An image of more pixels than view decodes is refused before decoding.
func TestViewRefusesHugeImage(t *testing.T) {
	s, ws := newTestSandbox(t)
	data := encodePNG(t, gradient(1, 1))
	const ihdr = 8 + 8 // the signature, then the IHDR chunk's length and type
	binary.BigEndian.PutUint32(data[ihdr:], 20_000)
	binary.BigEndian.PutUint32(data[ihdr+4:], 20_000)
	binary.BigEndian.PutUint32(data[ihdr+13:], crc32.ChecksumIEEE(data[ihdr-4:ihdr+13]))
	writeImage(t, ws, "huge.png", data)
	r := view(t, s, limitsOf(0, 0), contract.ViewArgs{Path: "huge.png"})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "20000×20000 pixels, more than")
}

// noise is a width×height image of random pixels, which no encoding makes
// small: a PNG of it takes about 3 bytes a pixel.
func noise(width, height int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range img.Pix {
		img.Pix[i] = uint8(rng.Uint32())
	}
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	return img
}

// sentBytes is the bytes of the images of a result, and their MIME types.
func sentBytes(r models.ToolResult) (int, []string) {
	total, mimes := 0, []string(nil)
	for _, part := range r.Content {
		if part.Kind == models.ContentKindImage {
			total += len(part.Data)
			mimes = append(mimes, part.MIMEType)
		}
	}
	return total, mimes
}

// A PNG that takes more bytes than a result holds, as a photograph saved as
// a PNG does, is sent as a JPEG; a PNG within them stays a PNG.
func TestViewSendsAPNGTooLargeAsAJPEG(t *testing.T) {
	s, ws := newTestSandbox(t)
	limits := imageLimits{edge: 2576, pixels: 3_750_000, bytes: 400_000}
	writeImage(t, ws, "photo.png", encodePNG(t, noise(500, 400)))
	writeImage(t, ws, "scan.png", encodePNG(t, gradient(500, 400)))
	for _, args := range []contract.ViewArgs{{Path: "photo.png"}, {Path: "photo.png", Region: &contract.ViewRegion{X: 10, Y: 10, Width: 480, Height: 380}}} {
		r := view(t, s, limits, args)
		wantStatus(t, r, models.ToolResultStatusOK)
		if total, mimes := sentBytes(r); total > limits.bytes || len(mimes) != 1 || mimes[0] != mimeJPEG {
			t.Errorf("%+v sent %d bytes as %v, want at most %d as a JPEG", args, total, mimes, limits.bytes)
		}
	}
	r := view(t, s, limits, contract.ViewArgs{Path: "scan.png"})
	if _, mimes := sentBytes(r); len(mimes) != 1 || mimes[0] != mimePNG {
		t.Errorf("a PNG within the bytes was sent as %v, want a PNG", mimes)
	}
}

// A JPEG within the model's pixels and over a result's bytes is encoded
// again, not sent as it is stored.
func TestViewEncodesAJPEGTooLargeAgain(t *testing.T) {
	s, ws := newTestSandbox(t)
	var stored bytes.Buffer
	if err := jpeg.Encode(&stored, noise(500, 400), &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	limits := imageLimits{edge: 2576, pixels: 3_750_000, bytes: stored.Len() - 1}
	writeImage(t, ws, "fine.jpg", stored.Bytes())
	r := view(t, s, limits, contract.ViewArgs{Path: "fine.jpg"})
	wantStatus(t, r, models.ToolResultStatusOK)
	if total, _ := sentBytes(r); total > limits.bytes || images(t, r)[0].Bounds().Dx() != 500 {
		t.Errorf("sent %d bytes at %v, want at most %d at 500 wide", total, images(t, r)[0].Bounds(), limits.bytes)
	}
}

// An image that takes more bytes than a result holds even as a JPEG is
// refused, and the bytes of a call's images are counted together, so tiles
// that pass them are refused too.
func TestViewRefusesTooManyBytes(t *testing.T) {
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "noise.png", encodePNG(t, noise(500, 400)))
	r := view(t, s, imageLimits{edge: 2576, pixels: 3_750_000, bytes: 20_000}, contract.ViewArgs{Path: "noise.png"})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "even as a JPEG", "over the 20000 a result holds", "View a smaller region of it")

	limits := imageLimits{edge: 250, pixels: 50_000, bytes: 150_000}
	whole := view(t, s, limits, contract.ViewArgs{Path: "noise.png"})
	wantStatus(t, whole, models.ToolResultStatusOK)
	tiled := view(t, s, limits, contract.ViewArgs{Path: "noise.png", Tiles: true})
	wantStatus(t, tiled, models.ToolResultStatusFailed)
	wantContains(t, tiled, "a result holds for each of its")
}

// The bytes a result holds of images fit one Message of the runtime, which
// holds each image twice, in base64.
func TestViewResultFitsOneMessage(t *testing.T) {
	image := models.ContentPart{Kind: models.ContentKindImage, MIMEType: mimeJPEG, Data: make([]byte, maxResultImageBytes)}
	text := models.ContentPart{Kind: models.ContentKindText, Text: strings.Repeat("x", 4096)}
	result := models.ToolResult{Status: models.ToolResultStatusOK, Content: []models.ContentPart{text, image}}
	message := models.Message{Role: models.RoleToolResult, Parts: result.Content, ToolResult: &result}
	encoded, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	if limit := core.DefaultLimits().MaxMessageBytes; uint64(len(encoded)) > limit {
		t.Fatalf("a result of %d bytes of images takes a Message of %d bytes, over the runtime's %d", maxResultImageBytes, len(encoded), limit)
	}
}

// A file that is no image is refused from its head, not read whole.
func TestViewReadsOnlyTheHeadOfAFileThatIsNoImage(t *testing.T) {
	s, ws := newTestSandbox(t)
	const size = 256 << 20
	path := filepath.Join(ws, "disk.img")
	if err := os.WriteFile(path, []byte("no image\x00"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, size); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	r := view(t, s, limitsOf(0, 0), contract.ViewArgs{Path: "disk.img"})
	runtime.ReadMemStats(&after)
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "is not an image view shows")
	if read := after.TotalAlloc - before.TotalAlloc; read > size/8 {
		t.Errorf("view took %d bytes of memory to refuse a file of %d that is no image", read, size)
	}
}

// The description names the formats view converts only where it converts them.
func TestViewDescriptionNamesConversionOnlyOnMacOS(t *testing.T) {
	s, _ := newTestSandbox(t)
	for system, want := range map[string]bool{"darwin": true, "linux": false, "windows": false} {
		s.system = system
		if got := strings.Contains(viewTool{s: s, limits: limitsOf(0, 0)}.Spec().Description, "HEIC"); got != want {
			t.Errorf("on %s the description names HEIC: %v, want %v", system, got, want)
		}
	}
}

// A file that is no image is refused.
func TestViewRefusesText(t *testing.T) {
	s, ws := newTestSandbox(t)
	writeFile(t, filepath.Join(ws, "cars.txt"), "BMW and others\n")
	r := view(t, s, limitsOf(0, 0), contract.ViewArgs{Path: "cars.txt"})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "is not an image view shows")
}

// heicHead is the head of a HEIC file.
const heicHead = "\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic"

// Off macOS a HEIC file is refused, with how to convert it.
func TestViewRefusesHEICOffMacOS(t *testing.T) {
	s, ws := newTestSandbox(t)
	s.system = "linux"
	writeFile(t, filepath.Join(ws, "photo.heic"), heicHead)
	r := view(t, s, limitsOf(0, 0), contract.ViewArgs{Path: "photo.heic"})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "is a HEIC image, and view converts one only on macOS", `"$GOTATO_SCRATCHPAD/photo.jpg"`)
}

// On macOS a HEIC file is converted with sips and sent as a JPEG.
func TestViewConvertsHEIC(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("sips is macOS's")
	}
	if _, err := exec.LookPath("sips"); err != nil {
		t.Skip("no sips")
	}
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "photo.png", encodePNG(t, gradient(64, 48)))
	heic := filepath.Join(ws, "photo.heic")
	if out, err := exec.Command("sips", "-s", "format", "heic", filepath.Join(ws, "photo.png"), "--out", heic).CombinedOutput(); err != nil {
		t.Skipf("sips cannot write HEIC here: %v: %s", err, out)
	}
	r := view(t, s, limitsOf(0, 0), contract.ViewArgs{Path: "photo.heic"})
	img := images(t, r)[0]
	if img.Bounds().Dx() != 64 || img.Bounds().Dy() != 48 || r.Content[1].MIMEType != mimeJPEG {
		t.Fatalf("sent %s %v, want a 64×48 JPEG", r.Content[1].MIMEType, img.Bounds())
	}
	wantContains(t, r, "photo.heic: JPEG converted from HEIC, 64×48 pixels.")
	if entries, _ := os.ReadDir(filepath.Join(s.cfg.ScratchDir, string(testSession))); len(entries) != 0 {
		t.Fatalf("the Scratchpad keeps %d files, want the converted copy removed", len(entries))
	}
}

// read refuses an image and points to view.
func TestReadPointsToView(t *testing.T) {
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "pic.png", encodePNG(t, gradient(2, 2)))
	r := call(t, s, contract.ToolRead, contract.ReadArgs{Path: "pic.png"})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "with the view tool")
}

// webpChunk is a WebP chunk of fourCC with data.
func webpChunk(fourCC string, data []byte) []byte {
	return append(binary.LittleEndian.AppendUint32([]byte(fourCC), uint32(len(data))), data...)
}

// A WebP goes as it is, without its Exif chunk, its flags and size to match.
func TestViewWebPWithoutExif(t *testing.T) {
	s, ws := newTestSandbox(t)
	vp8x := []byte{0x08, 0, 0, 0, 63, 1, 0, 199, 0, 0} // the Exif flag, then 320-1 and 200-1
	body := append(append([]byte("WEBP"), webpChunk("VP8X", vp8x)...), webpChunk("EXIF", []byte("GPS!"))...)
	file := append(binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(body))), body...)
	writeImage(t, ws, "pic.webp", file)
	r := view(t, s, limitsOf(0, 0), contract.ViewArgs{Path: "pic.webp"})
	wantStatus(t, r, models.ToolResultStatusOK)
	sent := r.Content[1].Data
	if r.Content[1].MIMEType != mimeWebP || bytes.Contains(sent, []byte("GPS!")) || sent[20]&webpMetadataFlags != 0 ||
		int(binary.LittleEndian.Uint32(sent[4:])) != len(sent)-webpChunkHead {
		t.Fatalf("sent %s % x, want the WebP without its Exif", r.Content[1].MIMEType, sent)
	}
	wantContains(t, r, "pic.webp: WebP, 320×200 pixels.")
}
