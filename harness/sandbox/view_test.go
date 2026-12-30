package sandbox

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/picture"
	"github.com/jinhuang712/gotato/harness/internal/picture/picturetest"
	"github.com/jinhuang712/gotato/models"
)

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

// The markers of the JPEG segments that the tests write, and the EXIF tag of an
// image's orientation.
const (
	exifMarker     = 0xE1
	iccMarker      = 0xE2
	commentMarker  = 0xFE
	orientationTag = 0x0112
)

// jpegSegmentOf is a JPEG segment of marker with body.
func jpegSegmentOf(marker byte, body []byte) []byte {
	seg := []byte{0xFF, marker, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(body)+2))
	return append(seg, body...)
}

// exifOf is an Exif APP1 segment whose IFD0 holds entries, each a tag and
// a SHORT value, big-endian.
func exifOf(entries map[uint16]uint16) []byte {
	return jpegSegmentOf(exifMarker, append([]byte("Exif\x00\x00"), exifTIFF(entries)...))
}

// exifTIFF is the TIFF structure of EXIF data whose IFD0 holds entries, as a
// PNG's eXIf chunk holds it.
func exifTIFF(entries map[uint16]uint16) []byte {
	tiff := []byte("MM\x00\x2a\x00\x00\x00\x08")
	tiff = binary.BigEndian.AppendUint16(tiff, uint16(len(entries)))
	for tag, value := range entries {
		tiff = binary.BigEndian.AppendUint16(tiff, tag)
		tiff = binary.BigEndian.AppendUint16(tiff, 3) // SHORT
		tiff = binary.BigEndian.AppendUint32(tiff, 1)
		tiff = binary.BigEndian.AppendUint16(tiff, value)
		tiff = append(tiff, 0, 0)
	}
	return append(tiff, 0, 0, 0, 0) // no next IFD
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
func view(t *testing.T, s *Sandbox, limits picture.Limits, args contract.ViewArgs) models.ToolResult {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	use := models.ToolUse{SessionID: testSession, CallID: "c1", ToolID: contract.ToolView, Arguments: raw}
	tool := viewTool{s: s, limits: picture.LimitsOf(limits.Edge, limits.Pixels)}
	if limits.Bytes > 0 {
		tool.limits.Bytes = limits.Bytes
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
	for i, part := range r.Content {
		if part.Kind != models.ContentKindImage {
			continue
		}
		// Each image follows the text that says what it is.
		if r.Content[i-1].Kind != models.ContentKindText || !strings.Contains(r.Content[i-1].Text, fmt.Sprintf("Image %d, ", len(out)+1)) {
			t.Fatalf("image %d does not follow its line:\n%s", len(out)+1, textOf(r))
		}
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
	t.Parallel()
	s, ws := newTestSandbox(t)
	clean := picturetest.PNG(t, picturetest.Gradient(10, 6))
	writeImage(t, ws, "small.png", withPNGChunk(clean, pngChunk("tEXt", []byte("Author\x00someone"))))
	r := view(t, s, picture.LimitsOf(0, 0), contract.ViewArgs{Path: "small.png"})
	images(t, r)
	if r.Content[1].MIMEType != picture.MIMEPNG || !bytes.Equal(r.Content[1].Data, clean) {
		t.Fatalf("sent %s of %d bytes, want the PNG without its tEXt chunk", r.Content[1].MIMEType, len(r.Content[1].Data))
	}
	wantContains(t, r, "small.png: PNG, 10×6 pixels.", "Image 1, the whole image, sent at 10×6 (scale 1).")
	if r.Metadata[contract.MetaPath] != filepath.Join(ws, "small.png") {
		t.Fatalf("metadata = %v", r.Metadata)
	}
}

// sidewaysHalves is a 40×20 image stored sideways: red on its left half and
// blue on its right, which orientation 6 puts red on top.
func sidewaysHalves() *image.RGBA {
	stored := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := range 20 {
		for x := range 40 {
			stored.SetRGBA(x, y, color.RGBA{R: uint8(255 * (1 - x/20)), B: uint8(255 * (x / 20)), A: 255})
		}
	}
	return stored
}

// wantUprightHalves fails unless r sends sidewaysHalves turned upright: 20×40
// with its red half on top.
func wantUprightHalves(t *testing.T, r models.ToolResult) {
	t.Helper()
	img := images(t, r)[0]
	if b := img.Bounds(); b.Dx() != 20 || b.Dy() != 40 {
		t.Fatalf("sent %v, want 20×40", b)
	}
	red := func(y int) uint16 { return color.RGBA64Model.Convert(img.At(10, y)).(color.RGBA64).R }
	top, bottom := red(5), red(35)
	if top < 0xc000 || bottom > 0x4000 {
		t.Fatalf("red on top = %#x, at the bottom = %#x; want the stored left half on top", top, bottom)
	}
}

// A JPEG of EXIF orientation 6 is sent turned upright: its left half on top.
func TestViewTurnsJPEGUpright(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "turned.jpg", encodeJPEG(t, sidewaysHalves(), exifOf(map[uint16]uint16{orientationTag: 6})))
	r := view(t, s, picture.LimitsOf(0, 0), contract.ViewArgs{Path: "turned.jpg"})
	wantUprightHalves(t, r)
	wantContains(t, r, "turned.jpg: JPEG, 20×40 pixels, turned upright by its EXIF orientation 6.")
	if sendsSegment(t, r.Content[1].Data, exifMarker) {
		t.Fatal("the sent JPEG still has an APP1 segment")
	}
}

// A PNG whose eXIf chunk states orientation 6, as macOS's sips writes one
// converted from a phone's HEIC, is sent turned upright too.
func TestViewTurnsPNGUpright(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	stored := picturetest.PNG(t, sidewaysHalves())
	writeImage(t, ws, "turned.png", withPNGChunk(stored, pngChunk("eXIf", exifTIFF(map[uint16]uint16{orientationTag: 6}))))
	r := view(t, s, picture.LimitsOf(0, 0), contract.ViewArgs{Path: "turned.png"})
	wantUprightHalves(t, r)
	wantContains(t, r, "turned.png: PNG, 20×40 pixels, turned upright by its EXIF orientation 6.")
}

// sendsSegment reports whether a JPEG has a segment of marker.
func sendsSegment(t *testing.T, data []byte, marker byte) bool {
	t.Helper()
	const scan = 0xDA
	for at := 2; at+4 <= len(data) && data[at] == 0xFF; at += 2 + int(binary.BigEndian.Uint16(data[at+2:])) {
		switch data[at+1] {
		case marker:
			return true
		case scan:
			return false
		}
	}
	t.Fatal("the sent JPEG cannot be walked")
	return false
}

// A JPEG whose Exif holds GPS goes as it is stored, without its Exif and
// comment, and with its ICC profile.
func TestViewDropsJPEGExif(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	const gpsIFD = 0x8825
	icc := jpegSegmentOf(iccMarker, []byte("ICC_PROFILE\x00\x01\x01profile"))
	data := encodeJPEG(t, picturetest.Gradient(30, 20), exifOf(map[uint16]uint16{gpsIFD: 26}), icc, jpegSegmentOf(commentMarker, []byte("shot at home")))
	writeImage(t, ws, "gps.jpg", data)
	r := view(t, s, picture.LimitsOf(0, 0), contract.ViewArgs{Path: "gps.jpg"})
	images(t, r)
	sent := r.Content[1].Data
	if sendsSegment(t, sent, exifMarker) || bytes.Contains(sent, []byte("Exif")) || bytes.Contains(sent, []byte("shot at home")) {
		t.Fatal("the sent JPEG still has its Exif or its comment")
	}
	if !sendsSegment(t, sent, iccMarker) {
		t.Fatal("the sent JPEG lost its ICC profile")
	}
	if len(sent) != len(data)-len(exifOf(map[uint16]uint16{gpsIFD: 26}))-len("shot at home")-len(jpegSegmentOf(commentMarker, nil)) {
		t.Fatalf("sent %d bytes of %d; want the file less its Exif and comment", len(sent), len(data))
	}
}

// A large image is shrunk to fit both limits, whichever binds.
func TestViewShrinksToTheLimits(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name          string
		limits        picture.Limits
		width, height int
	}{
		{"edge", picture.Limits{Edge: 100, Pixels: 1_000_000}, 100, 50},
		{"pixels", picture.Limits{Edge: 1000, Pixels: 6000}, 109, 54},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, ws := newTestSandbox(t)
			writeImage(t, ws, "wide.png", picturetest.PNG(t, picturetest.Gradient(400, 200)))
			r := view(t, s, c.limits, contract.ViewArgs{Path: "wide.png"})
			b := images(t, r)[0].Bounds()
			if b.Dx() != c.width || b.Dy() != c.height || !c.limits.Fits(b.Dx(), b.Dy()) {
				t.Fatalf("sent %d×%d, want %d×%d", b.Dx(), b.Dy(), c.width, c.height)
			}
		})
	}
}

// An image of more pixels than view decodes is refused before decoding.
func TestViewRefusesHugeImage(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	data := picturetest.PNG(t, picturetest.Gradient(1, 1))
	const ihdr = 8 + 8 // the signature, then the IHDR chunk's length and type
	binary.BigEndian.PutUint32(data[ihdr:], 20_000)
	binary.BigEndian.PutUint32(data[ihdr+4:], 20_000)
	binary.BigEndian.PutUint32(data[ihdr+13:], crc32.ChecksumIEEE(data[ihdr-4:ihdr+13]))
	writeImage(t, ws, "huge.png", data)
	r := view(t, s, picture.LimitsOf(0, 0), contract.ViewArgs{Path: "huge.png"})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "20000×20000 pixels, more than")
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
	t.Parallel()
	s, ws := newTestSandbox(t)
	limits := picture.Limits{Edge: 2576, Pixels: 3_750_000, Bytes: 400_000}
	writeImage(t, ws, "photo.png", picturetest.PNG(t, picturetest.Noise(500, 400)))
	writeImage(t, ws, "scan.png", picturetest.PNG(t, picturetest.Gradient(500, 400)))
	for _, args := range []contract.ViewArgs{{Path: "photo.png"}, {Path: "photo.png", Region: &contract.ViewRegion{Left: 2, Top: 2.5, Right: 98, Bottom: 97.5}}} {
		r := view(t, s, limits, args)
		wantStatus(t, r, models.ToolResultStatusOK)
		// The images of the call together stay within the bytes, the first of them a JPEG.
		if total, mimes := sentBytes(r); total > limits.Bytes || len(mimes) == 0 || mimes[0] != picture.MIMEJPEG {
			t.Errorf("%+v sent %d bytes as %v, want at most %d, the first a JPEG\n%s", args, total, mimes, limits.Bytes, r.Content[0].Text)
		}
	}
	r := view(t, s, limits, contract.ViewArgs{Path: "scan.png"})
	if _, mimes := sentBytes(r); len(mimes) == 0 || mimes[0] != picture.MIMEPNG {
		t.Errorf("a PNG within the bytes was sent as %v, want a PNG first", mimes)
	}
}

// A JPEG within the model's pixels and over a result's bytes is encoded
// again, not sent as it is stored.
func TestViewEncodesAJPEGTooLargeAgain(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	var stored bytes.Buffer
	if err := jpeg.Encode(&stored, picturetest.Noise(500, 400), &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	limits := picture.Limits{Edge: 2576, Pixels: 3_750_000, Bytes: stored.Len() - 1}
	writeImage(t, ws, "fine.jpg", stored.Bytes())
	r := view(t, s, limits, contract.ViewArgs{Path: "fine.jpg"})
	wantStatus(t, r, models.ToolResultStatusOK)
	if total, _ := sentBytes(r); total > limits.Bytes || images(t, r)[0].Bounds().Dx() != 500 {
		t.Errorf("sent %d bytes at %v, want at most %d at 500 wide", total, images(t, r)[0].Bounds(), limits.Bytes)
	}
}

// An image that takes more bytes than a result holds even as a JPEG is
// refused.
func TestViewRefusesTooManyBytes(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "noise.png", picturetest.PNG(t, picturetest.Noise(500, 400)))
	r := view(t, s, picture.Limits{Edge: 2576, Pixels: 3_750_000, Bytes: 20_000}, contract.ViewArgs{Path: "noise.png"})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "even as a JPEG", "over the 20000 a result holds", "View a smaller region of it")
}

// The bytes a result holds of images fit one Message of the runtime, which
// holds each image once, in base64.
func TestViewResultFitsOneMessage(t *testing.T) {
	t.Parallel()
	image := models.ContentPart{Kind: models.ContentKindImage, MIMEType: picture.MIMEJPEG, Data: make([]byte, picture.MaxResultBytes)}
	text := models.ContentPart{Kind: models.ContentKindText, Text: strings.Repeat("x", 4096)}
	result := models.ToolResult{Status: models.ToolResultStatusOK, Content: []models.ContentPart{text, image}}
	message := models.Message{Role: models.RoleToolResult, Parts: result.Content, ToolResult: &result}
	result.Content = nil
	encoded, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	if limit := core.DefaultLimits().MaxMessageBytes; uint64(len(encoded)) > limit {
		t.Fatalf("a result of %d bytes of images takes a Message of %d bytes, over the runtime's %d", picture.MaxResultBytes, len(encoded), limit)
	}
}

// A file that is no image is refused from its head, not read whole. It runs
// alone, since the memory it reads is that of the whole process.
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
	r := view(t, s, picture.LimitsOf(0, 0), contract.ViewArgs{Path: "disk.img"})
	runtime.ReadMemStats(&after)
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "is not an image view shows")
	if read := after.TotalAlloc - before.TotalAlloc; read > size/8 {
		t.Errorf("view took %d bytes of memory to refuse a file of %d that is no image", read, size)
	}
}

// The description names the formats view converts only where it converts them.
func TestViewDescriptionNamesConversionOnlyOnMacOS(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	for system, want := range map[string]bool{"darwin": true, "linux": false, "windows": false} {
		s.system = system
		if got := strings.Contains(viewTool{s: s, limits: picture.LimitsOf(0, 0)}.Spec().Description, "HEIC"); got != want {
			t.Errorf("on %s the description names HEIC: %v, want %v", system, got, want)
		}
	}
}

// A file that is no image is refused.
func TestViewRefusesText(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeFile(t, filepath.Join(ws, "cars.txt"), "BMW and others\n")
	r := view(t, s, picture.LimitsOf(0, 0), contract.ViewArgs{Path: "cars.txt"})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "is not an image view shows")
}

// read refuses an image and points to view.
func TestReadPointsToView(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "pic.png", picturetest.PNG(t, picturetest.Gradient(2, 2)))
	r := call(t, s, contract.ToolRead, contract.ReadArgs{Path: "pic.png"})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "with the view tool")
}

func TestViewScratchpadSetsScratchpadMetadata(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	scratch, err := s.MakeScratchpad(testSession)
	if err != nil {
		t.Fatalf("MakeScratchpad: %v", err)
	}
	writeImage(t, scratch, "shot.png", picturetest.PNG(t, picturetest.Gradient(4, 4)))
	r := view(t, s, picture.LimitsOf(0, 0), contract.ViewArgs{Path: filepath.Join(scratch, "shot.png")})
	wantStatus(t, r, models.ToolResultStatusOK)
	if r.Metadata[contract.MetaScratchpad] != "true" {
		t.Fatalf("view scratchpad metadata = %v, want %s=true", r.Metadata, contract.MetaScratchpad)
	}
}
