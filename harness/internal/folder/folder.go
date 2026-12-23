// Package folder turns what a person wrote for a folder into its real path, the
// one name by which programs know it. Two folders are one when their real paths
// are equal.
//
// [LIMITATION] on a file system that takes letters of another case for the same, such as that of macOS, one folder written in two cases has two real paths.
package folder

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Resolve is the real path of the directory a person named, which has to be there.
func Resolve(asked string) (string, error) {
	path, err := filepath.Abs(asked)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", path)
	}
	return filepath.EvalSymlinks(path)
}

// Real is the real path of the absolute path, as far as it is there: what is
// missing of it follows as it is written. Any other text is returned unchanged, as
// the name of a workspace that is no folder of this machine.
func Real(path string) string {
	if !filepath.IsAbs(path) {
		return path
	}
	path = filepath.Clean(path)
	resolved, err := filepath.EvalSymlinks(path)
	switch parent := filepath.Dir(path); {
	case err == nil:
		return resolved
	case errors.Is(err, fs.ErrNotExist) && parent != path:
		return filepath.Join(Real(parent), filepath.Base(path))
	}
	return path
}
