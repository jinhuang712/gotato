// Package settingsfile changes the files of settings that a person also writes
// by hand: one change at a time among the processes that share the directory,
// and without a change of what the person wrote elsewhere in the file.
package settingsfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jinhuang712/gotato/harness/internal/filelock"
	"github.com/jinhuang712/gotato/harness/internal/fsname"
)

const (
	// lockName is the lock of every settings file of a directory.
	lockName = ".settings.lock"
	// The modes are the person's only, since the files may hold keys.
	fileMode = 0o600
	dirMode  = 0o700
)

// Edit reads the file at path, lets change give its new text, and writes it
// whole. A missing file reads as no text, and an error of change, which is
// returned as it is, leaves the file as it was. change must not call Edit.
func Edit(path string, change func(text []byte) ([]byte, error)) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return fmt.Errorf("settings: make %s: %w", dir, err)
	}
	// [CONCURRENCY] each writer reads the file, changes it and writes it whole; two at once, also in two Daemons, would lose one change.
	release, err := filelock.Acquire(filepath.Join(dir, lockName), fileMode)
	if err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	defer release()
	text, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("settings: read %s: %w", path, err)
	}
	text, err = change(text)
	if err != nil {
		return err
	}
	// [DATA-LOSS] a half-written file never stays beside the person's own.
	if err := fsname.WriteFileAtomic(path, text, fileMode); err != nil {
		return fmt.Errorf("settings: write %s: %w", path, err)
	}
	return nil
}
