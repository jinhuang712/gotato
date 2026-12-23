package store

import (
	"errors"
	"os"
	"path/filepath"
)

// writeTemp writes data to a new temporary file in dir and returns its path, for
// the caller to give it its name in one step. settle is what is done with the
// written file before it is closed: (*os.File).Sync, or unsynced.
func writeTemp(dir string, data []byte, settle func(*os.File) error) (path string, err error) {
	tmp, err := os.CreateTemp(dir, tmpPrefix+"*")
	if err != nil {
		return "", err
	}
	_, err = tmp.Write(data)
	if err == nil {
		err = settle(tmp)
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		_ = os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

// unsynced leaves a file to the operating system to write out. After a power cut
// it can be empty or cut short under its new name.
func unsynced(*os.File) error { return nil }

// replaceFile replaces the file at path with data, in one rename, so a reader
// sees the old file or the new one and never half of it. It makes the directory
// of path when it is missing.
func replaceFile(path string, data []byte, settle func(*os.File) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return err
	}
	tmp, err := writeTemp(dir, data, settle)
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// syncDir fsyncs a directory, so that a completed link or rename is durable.
func syncDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	// [LIMITATION] some file systems refuse to sync a directory; there the link is still ordered, and nothing more can be had.
	if err := dir.Sync(); err != nil && !errors.Is(err, os.ErrInvalid) {
		return err
	}
	return nil
}
