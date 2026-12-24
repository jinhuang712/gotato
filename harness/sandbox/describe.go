package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jinhuang712/gotato/harness/internal/fsname"
	"github.com/jinhuang712/gotato/harness/internal/picture"
)

// describeHeadBytes is the head of an image DescribeFile reads to measure it.
// The size of a JPEG stands after its metadata, which may hold a preview.
const describeHeadBytes = 1 << 20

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
	if ending := fsname.Ending(filepath.ToSlash(path)); ending != "" {
		kind = strings.ToUpper(ending[1:]) + " file"
	}
	if err != nil {
		return kind + ", " + describeBytes(info.Size())
	}
	format := picture.Sniff(head[:min(len(head), picture.HeadBytes)])
	if format.Name == "" {
		return kind + ", " + describeBytes(info.Size())
	}
	if size, _, err := picture.Measure(head, format); err == nil {
		return fmt.Sprintf("%s image, %s pixels", format.Name, describeSize(size.X, size.Y))
	}
	return format.Name + " image, " + describeBytes(info.Size())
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
