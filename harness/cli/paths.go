package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jinhuang712/gotato/harness/contract"
)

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
	case contract.IsImage(name):
		kind = contract.AttachedImage
	}
	a := contract.Attachment{Path: name, Label: fmt.Sprintf("%s #%d", kind, number)}
	if !a.Valid() {
		return contract.Attachment{}, errors.New("invalid attachment path")
	}
	return a, nil
}
