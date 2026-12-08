package sandbox

import (
	"bytes"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// describeHeadBytes is the head of an image DescribeFile reads to measure it.
// The size of a JPEG stands after its metadata, which may hold a preview.
const describeHeadBytes = 1 << 20

// fileEnding is an ending that names a file's type.
var fileEnding = regexp.MustCompile(`^\.[A-Za-z0-9]{1,8}$`)

// DescribeFile says in a few words what the file at path is, as a message
// that hands it over tells the model: an image's format and upright size, and
// the type and size of any other file.
func DescribeFile(path string) string {
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return "not found"
	case info.IsDir():
		return "folder"
	case !info.Mode().IsRegular():
		// [LIVENESS] opening a pipe waits for someone to write to it.
		return "special file"
	}
	kind := "file"
	if ending := filepath.Ext(path); fileEnding.MatchString(ending) {
		kind = strings.ToUpper(ending[1:]) + " file"
	}
	head, err := readUpTo(path, describeHeadBytes)
	if err != nil {
		return kind + ", " + describeBytes(info.Size())
	}
	format := sniffImage(head[:min(len(head), headBytes)])
	if format.name == "" {
		return kind + ", " + describeBytes(info.Size())
	}
	if width, height := uprightSize(head, format); width > 0 && height > 0 {
		return fmt.Sprintf("%s image, %s pixels", format.name, describeSize(width, height))
	}
	return format.name + " image, " + describeBytes(info.Size())
}

// readUpTo reads the first bytes of the file at path, n at most.
func readUpTo(path string, n int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, n))
}

// uprightSize is the size of an image as a person sees it, read from the head
// of its file, or 0 when the head does not tell it.
func uprightSize(head []byte, format imageFormat) (width, height int) {
	if format.mime == mimeWebP {
		return webpSize(head)
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(head))
	if err != nil {
		return 0, 0
	}
	if format.mime == mimeJPEG {
		return jpegOrientation(head).upright(config.Width, config.Height)
	}
	return config.Width, config.Height
}

// describeBytes is a file's size in the unit a person reads it in.
func describeBytes(n int64) string {
	const thousand = 1000
	switch {
	case n < thousand:
		return fmt.Sprintf("%d bytes", n)
	case n < thousand*thousand:
		return fmt.Sprintf("%d KB", n/thousand)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(thousand*thousand))
}
