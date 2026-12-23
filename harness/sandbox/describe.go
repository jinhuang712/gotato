package sandbox

import (
	"errors"
	"fmt"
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
	if size, _, err := measure(head, format); err == nil {
		return fmt.Sprintf("%s image, %s pixels", format.name, describeSize(size.X, size.Y))
	}
	return format.name + " image, " + describeBytes(info.Size())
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
