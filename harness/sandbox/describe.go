package sandbox

import (
	"bytes"
	"errors"
	"fmt"
	"image"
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
	if err != nil {
		return "not found"
	}
	head, err := readHead(path, describeHeadBytes)
	switch {
	case errors.Is(err, errFolder):
		return "folder"
	case errors.Is(err, errSpecial):
		return "special file"
	}
	kind := "file"
	if ending := filepath.Ext(path); fileEnding.MatchString(ending) {
		kind = strings.ToUpper(ending[1:]) + " file"
	}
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
	return orientationOf(head, format.mime).upright(config.Width, config.Height)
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
