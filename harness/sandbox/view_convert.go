package sandbox

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

// convert turns the file at path, in the format name, into a JPEG with sips,
// in the Session's Scratchpad, and reads that.
func (v *viewing) convert(path, name string) string {
	if v.t.s.cfg.DisableShell {
		return fmt.Sprintf("%s is a %s image; only PNG, JPEG, GIF and WebP are supported without host image conversion.", path, name)
	}
	// [LIMITATION] only macOS ships a converter view can count on, so elsewhere the model is told how to convert.
	if v.t.s.system != "darwin" {
		base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		return fmt.Sprintf("%s is a %s image, and view converts one only on macOS. Convert it to JPEG or PNG first, "+
			"for example with ImageMagick: magick %s \"$%s/%s.jpg\", then view that.", path, name, shellQuote(path), contract.ScratchpadEnv, base)
	}
	dir, err := v.t.s.MakeScratchpad(v.session)
	if err != nil {
		return fmt.Sprintf("%s is a %s image, and converting it to JPEG failed: %v.", path, name, err)
	}
	data, err := convertWithSips(v.ctx, dir, path)
	if err != nil {
		return fmt.Sprintf("%s is a %s image, and converting it to JPEG failed: %v.", path, name, err)
	}
	v.pic = picture{data: data, format: imageFormat{mime: mimeJPEG, name: imageFormatNames[mimeJPEG]}, from: name}
	return v.measure()
}

// shellQuote quotes s for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// convertWithSips converts the image at path to a JPEG inside dir and returns
// its bytes; the temporary copy is removed once read.
func convertWithSips(ctx context.Context, dir, path string) ([]byte, error) {
	f, err := os.CreateTemp(dir, "view-*.jpg")
	if err != nil {
		return nil, err
	}
	out := f.Name()
	defer func() { _ = os.Remove(out) }()
	if err := f.Close(); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "sips", "-s", "format", "jpeg", path, "--out", out)
	if output, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("%w: %s", err, bytes.TrimSpace(output))
	}
	return os.ReadFile(out)
}
