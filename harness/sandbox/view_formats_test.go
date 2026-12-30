package sandbox

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/picture"
	"github.com/jinhuang712/gotato/harness/internal/picture/picturetest"
	"github.com/jinhuang712/gotato/models"
)

// heicHead is the head of a HEIC file.
const heicHead = "\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic"

// Off macOS a HEIC file is refused, with how to convert it.
func TestViewRefusesHEICOffMacOS(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	s.system = "linux"
	writeFile(t, filepath.Join(ws, "photo.heic"), heicHead)
	r := view(t, s, picture.LimitsOf(0, 0), contract.ViewArgs{Path: "photo.heic"})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "is a HEIC image, and view converts one only on macOS", `"$GOTATO_SCRATCHPAD/photo.jpg"`)
}

// On macOS a HEIC file is converted with sips and sent as a JPEG.
func TestViewConvertsHEIC(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("sips is macOS's")
	}
	if _, err := exec.LookPath("sips"); err != nil {
		t.Skip("no sips")
	}
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "photo.png", picturetest.PNG(t, picturetest.Gradient(64, 48)))
	heic := filepath.Join(ws, "photo.heic")
	if out, err := exec.Command("sips", "-s", "format", "heic", filepath.Join(ws, "photo.png"), "--out", heic).CombinedOutput(); err != nil {
		t.Skipf("sips cannot write HEIC here: %v: %s", err, out)
	}
	r := view(t, s, picture.LimitsOf(0, 0), contract.ViewArgs{Path: "photo.heic"})
	img := images(t, r)[0]
	if img.Bounds().Dx() != 64 || img.Bounds().Dy() != 48 || r.Content[1].MIMEType != picture.MIMEJPEG {
		t.Fatalf("sent %s %v, want a 64×48 JPEG", r.Content[1].MIMEType, img.Bounds())
	}
	wantContains(t, r, "photo.heic: JPEG converted from HEIC, 64×48 pixels.")
	if entries, _ := os.ReadDir(filepath.Join(s.cfg.ScratchDir, string(testSession))); len(entries) != 0 {
		t.Fatalf("the Scratchpad keeps %d files, want the converted copy removed", len(entries))
	}
}

// webpChunk is a WebP chunk of fourCC with data.
func webpChunk(fourCC string, data []byte) []byte {
	return append(binary.LittleEndian.AppendUint32([]byte(fourCC), uint32(len(data))), data...)
}

// A WebP goes as it is, without its Exif chunk, its flags and size to match.
func TestViewWebPWithoutExif(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	const metadataFlags = 0x08 | 0x04
	vp8x := []byte{0x08, 0, 0, 0, 63, 1, 0, 199, 0, 0} // the Exif flag, then 320-1 and 200-1
	body := append(append([]byte("WEBP"), webpChunk("VP8X", vp8x)...), webpChunk("EXIF", []byte("GPS!"))...)
	file := append(binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(body))), body...)
	writeImage(t, ws, "pic.webp", file)
	r := view(t, s, picture.LimitsOf(0, 0), contract.ViewArgs{Path: "pic.webp"})
	wantStatus(t, r, models.ToolResultStatusOK)
	sent := r.Content[1].Data
	if r.Content[1].MIMEType != picture.MIMEWebP || bytes.Contains(sent, []byte("GPS!")) || sent[20]&metadataFlags != 0 ||
		int(binary.LittleEndian.Uint32(sent[4:])) != len(sent)-8 {
		t.Fatalf("sent %s % x, want the WebP without its Exif", r.Content[1].MIMEType, sent)
	}
	wantContains(t, r, "pic.webp: WebP, 320×200 pixels.")
}

// webpFile is a WebP file whose first chunk is fourCC with data.
func webpFile(fourCC string, data []byte) []byte {
	body := append([]byte("WEBP"), webpChunk(fourCC, data)...)
	return append(binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(body))), body...)
}

// Where view converts nothing, a WebP it cannot send as it is is refused in
// words that do not say it is a format view shows.
func TestViewSaysWhyAWebPIsNotSent(t *testing.T) {
	t.Parallel()
	large := webpFile("VP8X", []byte{0, 0, 0, 0, 0x9f, 0x0f, 0, 0x9f, 0x0f, 0}) // 4000-1 each way
	for name, c := range map[string]struct {
		system string
		change func(s *Sandbox)
		wants  string
	}{
		"no shell":  {"darwin", func(s *Sandbox) { s.backend = backend{} }, "is a WebP image, which view sends here only as it is"},
		"off macOS": {"linux", func(*Sandbox) {}, "Convert it to JPEG or PNG first, for example with ImageMagick"},
	} {
		s, ws := newTestSandbox(t)
		s.system = c.system
		c.change(s)
		writeImage(t, ws, "big.webp", large)
		r := view(t, s, picture.LimitsOf(0, 0), contract.ViewArgs{Path: "big.webp"})
		wantStatus(t, r, models.ToolResultStatusFailed)
		wantContains(t, r, "is a WebP image, which view sends here only as it is", c.wants)
		if strings.Contains(textOf(r), "are supported") {
			t.Errorf("%s: %s", name, textOf(r))
		}
	}
}

// A WebP whose header states no size is refused where it cannot be converted,
// and not sent as an image of 0×0.
func TestViewSendsNoWebPWithoutASize(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	s.system = "linux"
	writeImage(t, ws, "broken.webp", webpFile("VP8 ", []byte{0, 0}))
	r := view(t, s, picture.LimitsOf(0, 0), contract.ViewArgs{Path: "broken.webp"})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "states no size")
}
