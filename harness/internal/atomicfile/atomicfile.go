// Package atomicfile replaces a file a person keeps, whole or not at all, where
// it really is: a link at its path stays, and the file it leads to changes.
package atomicfile

import (
	"crypto/rand"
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

// createTempAttempts bounds retrying unique staging filenames under umask.
const createTempAttempts = 8

// beforeUmask is the mode a new file of a person asks for, of which the kernel
// takes away the process umask.
const beforeUmask = 0o666

type filePerm struct {
	mode  os.FileMode
	umask bool
}

// WriteIf is Write unless ready, which it calls right before the rename, fails.
// The file then stays as it is, and the error is that of ready. Mode is always
// applied explicitly, including 0o000.
func WriteIf(path string, data []byte, mode os.FileMode, ready func() error) error {
	return writeFile(path, data, filePerm{mode: mode}, ready)
}

// WriteNewIf is WriteIf for a brand-new user file whose permissions are 0o666
// masked by the process umask without racing on syscall.Umask.
func WriteNewIf(path string, data []byte, ready func() error) error {
	return writeFile(path, data, filePerm{umask: true}, ready)
}

func writeFile(path string, data []byte, perm filePerm, ready func() error) error {
	path, err := Resolve(path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	tmp, err := createTemp(dir, perm)
	if err != nil {
		return fmt.Errorf("create temp in %s: %w", dir, err)
	}
	if err := fill(tmp, data, perm); err != nil {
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

// createTemp opens a unique staging file in dir. Explicit modes stage at 0o600
// before chmod so secret files are never transiently readable; umask mode stages
// with beforeUmask so the kernel applies the process umask atomically.
func createTemp(dir string, perm filePerm) (*os.File, error) {
	if !perm.umask {
		return os.CreateTemp(dir, ".tmp-*")
	}
	for range createTempAttempts {
		name := filepath.Join(dir, ".tmp-"+rand.Text())
		f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, beforeUmask)
		if !errors.Is(err, fs.ErrExist) {
			return f, err
		}
	}
	return nil, errors.New("could not allocate unique temp file")
}

// fill writes data to tmp, gives it perm.mode unless umask applies, and closes it once synced.
func fill(tmp *os.File, data []byte, perm filePerm) error {
	_, err := tmp.Write(data)
	if err == nil && !perm.umask {
		err = tmp.Chmod(perm.mode)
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
