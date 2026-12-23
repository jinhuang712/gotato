package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
)

// previewTime is how long the system has to draw a file.
const previewTime = 5 * time.Second

// errNoPreview is the answer on a system with no previewer.
var errNoPreview = errors.New("no previewer on this system")

// preview draws the file at path with Quick Look, as Finder shows it: a photo
// upright, and a document as its first page.
func preview(ctx context.Context, path string, pixels int) (image.Image, error) {
	if runtime.GOOS != "darwin" {
		return nil, errNoPreview
	}
	dir, err := os.MkdirTemp("", "gotato-preview-")
	if err != nil {
		return nil, fmt.Errorf("preview %s: %w", path, err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	// [LIVENESS] Quick Look never answers for some files, such as an empty PDF.
	ctx, cancel := context.WithTimeout(ctx, previewTime)
	defer cancel()
	cmd := exec.CommandContext(ctx, "qlmanage", "-t", "-s", strconv.Itoa(pixels), "-o", dir, path)
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("preview %s: %w", path, err)
	}
	f, err := os.Open(filepath.Join(dir, filepath.Base(path)+".png"))
	if err != nil {
		return nil, fmt.Errorf("preview %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	img, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("preview %s: %w", path, err)
	}
	return img, nil
}
