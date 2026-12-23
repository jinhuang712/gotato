// Package settingsfile changes the files of settings that a person also writes
// by hand: one change at a time among the processes that share the directory,
// and without a change of what the person wrote elsewhere in the file.
package settingsfile

import (
	"fmt"
	"os"
	"path/filepath"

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

// Edit lets change give the file its new text, and writes it whole. A file that
// is not there reads as no text, and an error of change, which is returned as it
// is, leaves the file as it was. change must not edit another settings file.
func (f File) Edit(change func(text []byte) ([]byte, error)) error {
	if f.path == "" {
		return ErrNoDir
	}
	dir := filepath.Dir(f.path)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return fmt.Errorf("settings: make %s: %w", dir, err)
	}
	// [CONCURRENCY] each writer reads the file, changes it and writes it whole; two at once, also in two Daemons, would lose one change.
	release, err := filelock.Acquire(filepath.Join(dir, lockName), fileMode)
	if err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	defer release()
	text, err := f.Text()
	if err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	text, err = change(text)
	if err != nil {
		return err
	}
	// [DATA-LOSS] a half-written file never stays beside the person's own.
	if err := atomicfile.Write(f.path, text, fileMode); err != nil {
		return fmt.Errorf("settings: write %s: %w", f.path, err)
	}
	return nil
}
