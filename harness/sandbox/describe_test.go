package sandbox

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/gotato/harness/internal/picture/picturetest"
)

// A file handed over is described by its format and the size a person sees.
func TestDescribeFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	turned := encodeJPEG(t, picturetest.Gradient(30, 20), exifOf(map[uint16]uint16{orientationTag: 6}))
	for name, c := range map[string]struct {
		data []byte
		want string
	}{
		"a.png":     {picturetest.PNG(t, picturetest.Gradient(30, 20)), "PNG image, 30×20 pixels"},
		"noending":  {picturetest.PNG(t, picturetest.Gradient(3, 2)), "PNG image, 3×2 pixels"},
		"photo.jpg": {turned, "JPEG image, 20×30 pixels"},
		"photo.png": {withPNGChunk(picturetest.PNG(t, picturetest.Gradient(30, 20)), pngChunk("eXIf", exifTIFF(map[uint16]uint16{orientationTag: 6}))), "PNG image, 20×30 pixels"},
		"cut.png":   {picturetest.PNG(t, picturetest.Gradient(30, 20))[:12], "PNG image, 12 bytes"},
		"lease.pdf": {make([]byte, 214_000), "PDF file, 214 KB"},
		"film.mov":  {make([]byte, 2_100_000), "MOV file, 2.1 MB"},
		"a.(b)":     {[]byte("x"), "file, 1 bytes"},
		"Makefile":  {nil, "file, 0 bytes"},
	} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, c.data, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := DescribeFile(path); got != c.want {
			t.Errorf("%s is %q, want %q", name, got, c.want)
		}
	}
	if got := DescribeFile(dir); got != "folder" {
		t.Errorf("a folder is %q", got)
	}
}
