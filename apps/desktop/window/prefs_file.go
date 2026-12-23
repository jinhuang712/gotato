package window

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// loadPrefs reads the Prefs kept at path. A path that is empty, missing,
// unreadable or not JSON gives the defaults, and a value it does not know
// gives that one's default.
func loadPrefs(path string) Prefs {
	p, err := readPrefs(path)
	// [FAILURE-CLASS] The window can still open with unreadable preferences.
	if err != nil {
		return defaultPrefs()
	}
	return p
}

func readPrefs(path string) (Prefs, error) {
	p := defaultPrefs()
	if path == "" {
		return p, nil
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	// What the file does not name keeps its default.
	if err := json.Unmarshal(data, &p); err != nil {
		return p, fmt.Errorf("read %s: %w", path, err)
	}
	return p.known(), nil
}

// savePrefs keeps p at path: it writes a temporary file beside it and
// renames it over the old one, so the file is never half written. An empty
// path keeps nothing.
func savePrefs(path string, p Prefs) error {
	if path == "" {
		return nil
	}
	path, err := prefsTarget(path)
	if err != nil {
		return fmt.Errorf("find the preferences: %w", err)
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the preferences: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, prefsDirMode); err != nil {
		return fmt.Errorf("make the preferences' folder: %w", err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("write the preferences: %w", err)
	}
	_, err = tmp.Write(append(data, '\n'))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	// [DATA-LOSS] a failed write leaves the old file whole and no temporary file behind.
	if err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write the preferences: %w", err)
	}
	return nil
}

// prefsTarget is the file that path leads to: path itself, or the file at the
// end of a link. A link with nothing at its end gives its place to the file.
func prefsTarget(path string) (string, error) {
	target, err := filepath.EvalSymlinks(path)
	if os.IsNotExist(err) {
		return path, nil
	}
	return target, err
}

// prefsDirMode is the mode of a folder made to keep the preferences in.
const (
	prefsDirMode  = 0o755
	prefsLockMode = 0o600
)

// updatePrefs serializes the read, edit and rename across the window and
// the command. Lock a stable file since rename replaces the preferences.
func updatePrefs(path string, edit func(*Prefs) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, prefsDirMode); err != nil {
		return err
	}
	f, err := os.OpenFile(path+".lock", os.O_RDWR|os.O_CREATE, prefsLockMode)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	// [CONCURRENCY] Two clients can otherwise each replace the other's edit.
	if err := lockPrefs(f); err != nil {
		return err
	}
	p, err := readPrefs(path)
	if err != nil {
		return err
	}
	if err := edit(&p); err != nil {
		return err
	}
	return savePrefs(path, p)
}
