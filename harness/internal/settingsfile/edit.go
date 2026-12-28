// Package settingsfile changes the files of settings that a person also writes
// by hand: one change at a time among the processes that share the directory, or
// whose directories link to one file, and without a change of what the person
// wrote elsewhere in the file.
package settingsfile

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/jinhuang712/gotato/harness/internal/atomicfile"
	"github.com/jinhuang712/gotato/harness/internal/filelock"
)

const (
	// lockName is the lock of every settings file of a directory.
	lockName = ".settings.lock"
	// The modes are the person's only, since the files may hold keys.
	fileMode = 0o600
	dirMode  = 0o700
)

// Edit lets change give the file its new text, and writes it whole when it is
// another. A file that is not there reads as no text, and an error of change,
// which is returned as it is, leaves the file as it was. change must not edit
// another settings file.
func (f File) Edit(change func(text []byte) ([]byte, error)) error {
	return f.alone(atomicfile.Resolve, func() error {
		text, err := f.Text()
		if err != nil {
			return fmt.Errorf("settings: %w", err)
		}
		changed, err := change(text)
		if err != nil {
			return err
		}
		if text != nil && bytes.Equal(text, changed) {
			return nil
		}
		// [DATA-LOSS] a half-written file never stays beside the person's own.
		if err := atomicfile.Write(f.path, changed, fileMode); err != nil {
			return fmt.Errorf("settings: write %s: %w", f.path, err)
		}
		return nil
	})
}

// SetAside renames the file to name, in its directory, so that nothing reads it
// and the person still has it.
func (f File) SetAside(name string) error {
	// The rename moves a link itself, so it does not matter where that leads.
	itself := func(path string) (string, error) { return path, nil }
	return f.alone(itself, func() error {
		if err := os.Rename(f.path, filepath.Join(filepath.Dir(f.path), name)); err != nil {
			return fmt.Errorf("settings: set %s aside: %w", f.path, err)
		}
		return nil
	})
}

// alone runs change while no other change of a file of the directory is under
// way, nor one that reaches by another path the file that resolve finds. It makes
// the directory of the file before.
func (f File) alone(resolve func(path string) (string, error), change func() error) error {
	if f.path == "" {
		return ErrNoDir
	}
	dir := filepath.Dir(f.path)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return fmt.Errorf("settings: make %s: %w", dir, err)
	}
	// [CONCURRENCY] each writer reads the file, changes it and writes it whole; two at once, also in two Daemons, would lose one change.
	release, err := filelock.Acquire(f.lock, fileMode)
	if err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	defer release()
	target, err := resolve(f.path)
	if err != nil {
		return fmt.Errorf("settings: follow %s: %w", f.path, err)
	}
	releaseTarget, err := lockTarget(filepath.Dir(target), filelock.Hold)
	if err != nil {
		return fmt.Errorf("settings: lock the directory %s leads to: %w", f.path, err)
	}
	defer releaseTarget()
	return change()
}

// lockTarget waits for the lock of the files that lie in dir, which is one for
// every path that leads there. hold takes the lock of dir itself; where a
// directory takes none, a file in the person's cache stands in. Neither leaves
// anything in dir.
//
// [CONCURRENCY] every change takes this lock after that of its configuration directory, so directories that link into each other never wait in a circle.
func lockTarget(dir string, hold func(*os.File) (func(), error)) (release func(), err error) {
	if runtime.GOOS != "windows" {
		d, err := os.Open(dir)
		if err != nil {
			return nil, err
		}
		release, err = hold(d)
		if !takesNoLock(err) {
			return release, err
		}
	}
	path, err := cachedLock(dir)
	if err != nil {
		return nil, err
	}
	return filelock.Acquire(path, fileMode)
}

// cachedLock is the path of the lock file that stands in for dir, in a directory
// of the person's cache that it makes.
func cachedLock(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		// Paths that differ in case alone lead to one directory there.
		dir = strings.ToLower(dir)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	locks := filepath.Join(cache, "gotato", "settings-locks")
	if err := os.MkdirAll(locks, dirMode); err != nil {
		return "", err
	}
	return filepath.Join(locks, fmt.Sprintf("%x.lock", sha256.Sum256([]byte(dir)))), nil
}

// takesNoLock reports whether err says that the file system locks no directory.
//
// [CONCURRENCY] any other error ends the change, since a peer may hold the directory itself and would not see the file that stands in.
func takesNoLock(err error) bool {
	return errors.Is(err, errors.ErrUnsupported) || errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.EISDIR)
}
