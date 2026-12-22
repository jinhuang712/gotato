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
	return jpegSegmentOf(jpegAPP1, append([]byte("Exif\x00\x00"), exifTIFF(entries)...))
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
	s, ws := newTestSandbox(t)
	clean := encodePNG(t, gradient(10, 6))
	writeImage(t, ws, "small.png", withPNGChunk(clean, pngChunk("tEXt", []byte("Author\x00someone"))))
	r := view(t, s, limitsOf(0, 0), contract.ViewArgs{Path: "small.png"})
	images(t, r)
	if r.Content[1].MIMEType != mimePNG || !bytes.Equal(r.Content[1].Data, clean) {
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
	top, _, _, _ := img.At(10, 5).RGBA()
	bottom, _, _, _ := img.At(10, 35).RGBA()
	if top < 0xc000 || bottom > 0x4000 {
		t.Fatalf("red on top = %#x, at the bottom = %#x; want the stored left half on top", top, bottom)
	}
}

// A JPEG of EXIF orientation 6 is sent turned upright: its left half on top.
func TestViewTurnsJPEGUpright(t *testing.T) {
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "turned.jpg", encodeJPEG(t, sidewaysHalves(), exifOf(map[uint16]uint16{tiffTagOrientation: 6})))
	r := view(t, s, limitsOf(0, 0), contract.ViewArgs{Path: "turned.jpg"})
	wantUprightHalves(t, r)
	wantContains(t, r, "turned.jpg: JPEG, 20×40 pixels, turned upright by its EXIF orientation 6.")
	if _, ok := sendsSegment(t, r.Content[1].Data, jpegAPP1); ok {
		t.Fatal("the sent JPEG still has an APP1 segment")
	}
}

// A PNG whose eXIf chunk states orientation 6, as macOS's sips writes one
// converted from a phone's HEIC, is sent turned upright too.
func TestViewTurnsPNGUpright(t *testing.T) {
	s, ws := newTestSandbox(t)
	stored := encodePNG(t, sidewaysHalves())
	writeImage(t, ws, "turned.png", withPNGChunk(stored, pngChunk("eXIf", exifTIFF(map[uint16]uint16{tiffTagOrientation: 6}))))
	r := view(t, s, limitsOf(0, 0), contract.ViewArgs{Path: "turned.png"})
	wantUprightHalves(t, r)
	wantContains(t, r, "turned.png: PNG, 20×40 pixels, turned upright by its EXIF orientation 6.")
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
	for _, args := range []contract.ViewArgs{{Path: "photo.png"}, {Path: "photo.png", Region: &contract.ViewRegion{Left: 2, Top: 2.5, Right: 98, Bottom: 97.5}}} {
		r := view(t, s, limits, args)
		wantStatus(t, r, models.ToolResultStatusOK)
		// The images of the call together stay within the bytes, the first of them a JPEG.
		if total, mimes := sentBytes(r); total > limits.bytes || len(mimes) == 0 || mimes[0] != mimeJPEG {
			t.Errorf("%+v sent %d bytes as %v, want at most %d, the first a JPEG\n%s", args, total, mimes, limits.bytes, r.Content[0].Text)
		}
	}
	r := view(t, s, limits, contract.ViewArgs{Path: "scan.png"})
	if _, mimes := sentBytes(r); len(mimes) == 0 || mimes[0] != mimePNG {
		t.Errorf("a PNG within the bytes was sent as %v, want a PNG first", mimes)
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
// refused.
func TestViewRefusesTooManyBytes(t *testing.T) {
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "noise.png", encodePNG(t, noise(500, 400)))
	r := view(t, s, imageLimits{edge: 2576, pixels: 3_750_000, bytes: 20_000}, contract.ViewArgs{Path: "noise.png"})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "even as a JPEG", "over the 20000 a result holds", "View a smaller region of it")
}

// The bytes a result holds of images fit one Message of the runtime, which
// holds each image once, in base64.
func TestViewResultFitsOneMessage(t *testing.T) {
	image := models.ContentPart{Kind: models.ContentKindImage, MIMEType: mimeJPEG, Data: make([]byte, maxResultImageBytes)}
	text := models.ContentPart{Kind: models.ContentKindText, Text: strings.Repeat("x", 4096)}
	result := models.ToolResult{Status: models.ToolResultStatusOK, Content: []models.ContentPart{text, image}}
	message := models.Message{Role: models.RoleToolResult, Parts: result.Content, ToolResult: &result}
	result.Content = nil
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

func TestViewScratchpadSetsScratchpadMetadata(t *testing.T) {
	s, _ := newTestSandbox(t)
	scratch, err := s.MakeScratchpad(testSession)
	if err != nil {
		t.Fatalf("MakeScratchpad: %v", err)
	}
	writeImage(t, scratch, "shot.png", encodePNG(t, gradient(4, 4)))
	r := view(t, s, limitsOf(0, 0), contract.ViewArgs{Path: filepath.Join(scratch, "shot.png")})
	wantStatus(t, r, models.ToolResultStatusOK)
	if r.Metadata[contract.MetaScratchpad] != "true" {
		t.Fatalf("view scratchpad metadata = %v, want %s=true", r.Metadata, contract.MetaScratchpad)
	}
}
