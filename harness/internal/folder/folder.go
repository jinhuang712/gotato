// Package folder turns what a person wrote for a folder into its real path, the
// one name by which programs know it. Two folders are one when their real paths
// are equal.
package folder

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Resolve is the real path of the directory a person named, which has to be there,
// in the letters its folders were made with.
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
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	return asMade(resolved), nil
}

// Real is the real path of the absolute path, as far as it is there: what is
// missing of it follows as it is written. Any other text is returned unchanged, as
// the name of a workspace that is no folder of this machine.
//
// It keeps the case of the letters, which Resolve put right before the path was
// stored: every read of a Session asks for Real, and to put them right takes a
// read of each folder on the way.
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

// asMade is a real path in the letters its folders were made with, since some
// file systems, such as those of macOS, take letters of another case for the
// same. A folder whose parent cannot be read keeps the letters it is given in.
func asMade(path string) string {
	parent, name := filepath.Dir(path), filepath.Base(path)
	if parent == path {
		return path
	}
	return filepath.Join(asMade(parent), nameIn(parent, name))
}

// namesAtOnce is how many names of a folder are read at a time.
const namesAtOnce = 256

// nameIn is the name that parent has for name. The name itself goes first, so
// two folders that differ in case alone stay two where a file system keeps both.
// It ends the reading, since a parent such as a folder of downloads or of
// temporary files has tens of thousands of names.
func nameIn(parent, name string) string {
	dir, err := os.Open(parent)
	if err != nil {
		return name
	}
	defer func() { _ = dir.Close() }()
	made := name
	for {
		names, err := dir.Readdirnames(namesAtOnce)
		if slices.Contains(names, name) {
			return name
		}
		if i := slices.IndexFunc(names, func(n string) bool { return strings.EqualFold(n, name) }); i >= 0 {
			made = names[i]
		}
		if errors.Is(err, io.EOF) {
			return made
		}
		if err != nil {
			return name
		}
	}
}
