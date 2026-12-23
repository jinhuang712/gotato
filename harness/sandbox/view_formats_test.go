package sandbox

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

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
