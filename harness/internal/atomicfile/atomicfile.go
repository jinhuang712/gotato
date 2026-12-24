// Package atomicfile replaces a file a person keeps, whole or not at all, where
// it really is: a link at its path stays, and the file it leads to changes.
package atomicfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Write replaces the file path leads to (Resolve) with data, in one rename, so
// a reader sees the old file or the new one and never half of it.
func Write(path string, data []byte, mode os.FileMode) error {
	return WriteIf(path, data, mode, func() error { return nil })
}

// WriteIf is Write unless ready, which it calls right before the rename, fails.
// The file then stays as it is, and the error is that of ready.
func WriteIf(path string, data []byte, mode os.FileMode, ready func() error) error {
	path, err := Resolve(path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp in %s: %w", dir, err)
	}
	if err := fill(tmp, data, mode); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := ready(); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("rename %s to %s: %w", tmp.Name(), path, err)
	}
	return nil
}

// fill writes data to tmp, gives it mode, and closes it once the disk has it.
func fill(tmp *os.File, data []byte, mode os.FileMode) error {
	_, err := tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return fmt.Errorf("write temp %s: %w", tmp.Name(), err)
	}
	return nil
}

// Resolve is where a write to path lands: the end of the symbolic links at
// path, also when no file is there yet.
//
// [DATA-LOSS] a rename over a link leaves the file it leads to, which a person keeps in a repository of their own, with the old text.
func Resolve(path string) (string, error) {
	end, err := filepath.EvalSymlinks(path)
	if !errors.Is(err, fs.ErrNotExist) {
		return end, err
	}
	next, err := os.Readlink(path)
	if err != nil {
		return path, nil
	}
	if !filepath.IsAbs(next) {
		dir, err := filepath.EvalSymlinks(filepath.Dir(path))
		if err != nil {
			return "", err
		}
		next = filepath.Join(dir, next)
	}
	return Resolve(next)
}
