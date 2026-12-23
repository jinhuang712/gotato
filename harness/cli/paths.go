package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

// directory is the whole path of a directory that is there, with no symbolic
// link in it.
func directory(name string) (string, error) {
	dir, err := filepath.Abs(name)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", dir)
	}
	return filepath.EvalSymlinks(dir)
}

func attachment(dir, name string, number int) (contract.Attachment, error) {
	if name == "" {
		return contract.Attachment{}, errors.New("empty attachment path")
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(dir, name)
	}
	info, err := os.Stat(name)
	if err != nil {
		return contract.Attachment{}, err
	}
	kind := contract.AttachedFile
	switch {
	case info.IsDir():
		kind = contract.AttachedFolder
	case !info.Mode().IsRegular():
		return contract.Attachment{}, fmt.Errorf("expected file or folder: %s", name)
	case slices.Contains(imageEndings, strings.ToLower(filepath.Ext(name))):
		kind = contract.AttachedImage
	}
	a := contract.Attachment{Path: name, Label: fmt.Sprintf("%s #%d", kind, number)}
	if !a.Valid() {
		return contract.Attachment{}, errors.New("invalid attachment path")
	}
	return a, nil
}

var imageEndings = []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".heic", ".heif", ".tiff", ".tif", ".bmp"}
