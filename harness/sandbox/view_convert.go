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

// converts reports whether view converts a format a model does not take.
//
// [LIMITATION] only macOS ships a converter view can count on, so elsewhere the model is told how to convert.
func (s *Sandbox) converts() bool { return s.hasShell() && s.system == "darwin" }

// convert turns the file at path, in the format name, into a JPEG with sips,
// in the Session's Scratchpad, and returns that.
func (v *viewing) convert(ctx context.Context, path, name string) (picture, string) {
	if !v.t.s.converts() {
		return picture{}, v.describeNotConverted(path, name)
	}
	pic, err := v.convertHere(ctx, path)
	if err != nil {
		return picture{}, fmt.Sprintf("%s is a %s image, and converting it to JPEG failed: %v.", path, name, err)
	}
	pic.from = name
	return pic, ""
}

func (v *viewing) convertHere(ctx context.Context, path string) (picture, error) {
	dir, err := v.t.s.MakeScratchpad(v.session)
	if err != nil {
		return picture{}, err
	}
	data, err := convertWithSips(ctx, dir, path)
	if err != nil {
		return picture{}, err
	}
	return pictureOf(data, imageFormat{mime: mimeJPEG, name: imageFormatNames[mimeJPEG]})
}

// describeNotConverted says why the file at path, in the format name, is not
// shown where view converts nothing, with how the model converts it when it has
// a shell.
func (v *viewing) describeNotConverted(path, name string) string {
	s := v.t.s
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	how := fmt.Sprintf(" Convert it to JPEG or PNG first, for example with ImageMagick: magick %s \"$%s/%s.jpg\", then view that.",
		shellQuote(path), contract.ScratchpadEnv, base)
	switch {
	case name == imageFormatNames[mimeWebP]:
		return s.withShell(fmt.Sprintf("%s is a WebP image, which view sends here only as it is: whole, and within %d pixels on the longer edge and %g megapixels.",
			path, v.t.limits.edge, float64(v.t.limits.pixels)/megapixel), how)
	case !s.hasShell():
		return fmt.Sprintf("%s is a %s image; only PNG, JPEG, GIF and WebP are supported without host image conversion.", path, name)
	}
	return fmt.Sprintf("%s is a %s image, and view converts one only on macOS.", path, name) + how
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
