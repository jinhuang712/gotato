// Package sessiondir keeps a folder for each Session under one root: the
// Scratchpads, and the files messages carried.
package sessiondir

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jinhuang712/gotato/harness/internal/fsname"
)

// mode is the mode of a folder: what a Session keeps is the person's alone.
const mode = 0o700

// Dirs is the folders of one root. It counts how often each is made, so a
// Sweep leaves a folder that a Session took into use while it ran.
type Dirs struct {
	root string

	mu sync.Mutex
	// gen grows each time a folder is made, and made holds the gen of a
	// folder's last time, by the folder's name.
	gen  uint64
	made map[string]uint64
}

// New returns the folders of root, which need not exist yet.
func New(root string) *Dirs { return &Dirs{root: root, made: map[string]uint64{}} }

// Path returns the folder of the Session id, which may not exist.
func (d *Dirs) Path(id string) (string, error) {
	// [SECURITY] an ID that is not one path element would name a folder outside the root.
	if !oneName(id) {
		return "", fmt.Errorf("the Session ID %q does not name a folder", id)
	}
	return filepath.Join(d.root, fsname.Encode(id)), nil
}

// Make returns the folder of the Session id, and creates it when it is missing.
func (d *Dirs) Make(id string) (string, error) {
	dir, err := d.Path(id)
	if err != nil {
		return "", err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.gen++
	d.made[filepath.Base(dir)] = d.gen
	return dir, os.MkdirAll(dir, mode)
}

// OfAnother reports whether the file at path lies in a folder of this root
// that is not the one of the Session id.
func (d *Dirs) OfAnother(id, path string) bool {
	dir := filepath.Dir(path)
	if Names(map[string]bool{id: true})[filepath.Base(dir)] {
		return false
	}
	// The folders are compared and not their names, since a link leads to the root by another one.
	root, rootErr := os.Stat(d.root)
	parent, parentErr := os.Stat(filepath.Dir(dir))
	return rootErr == nil && parentErr == nil && os.SameFile(root, parent)
}

// Remove removes the folder of the Session id with all it holds. A Session that
// has none is left as it is.
func (d *Dirs) Remove(id string) error {
	dir, err := d.Path(id)
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.removeLocked(filepath.Base(dir))
}

// Sweep removes the folders that keep, asked with the path of each, does not
// want. Prepare returns keep; a Sweep that finds no folder does not call it.
func (d *Dirs) Sweep(prepare func() (keep func(dir string) bool, err error)) error {
	// [DATA-LOSS] the folders are read before prepare lists the Sessions, so the folder of a Session created in between is not taken for one that nobody has.
	names, gen, err := d.list()
	if err != nil {
		return fmt.Errorf("read %s: %w", d.root, err)
	}
	if len(names) == 0 {
		return nil
	}
	keep, err := prepare()
	if err != nil {
		return err
	}
	var failed []error
	for _, name := range names {
		if !keep(filepath.Join(d.root, name)) {
			failed = append(failed, d.removeUnlessMade(name, gen))
		}
	}
	return errors.Join(failed...)
}

// list returns the names of the folders there are, and the gen they were read
// at.
func (d *Dirs) list() ([]string, uint64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	entries, err := os.ReadDir(d.root)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, 0, err
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	return names, d.gen, nil
}

// removeUnlessMade removes the folder name, unless it was made after gen.
func (d *Dirs) removeUnlessMade(name string, gen uint64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	// [DATA-LOSS] a Session took this folder into use after the Sweep listed it.
	if d.made[name] > gen {
		return nil
	}
	return d.removeLocked(name)
}

// removeLocked removes the folder name and forgets it. The caller holds d.mu.
func (d *Dirs) removeLocked(name string) error {
	if err := os.RemoveAll(filepath.Join(d.root, name)); err != nil {
		return err
	}
	delete(d.made, name)
	return nil
}

// Names returns the names of the folders of the Sessions that ids holds as
// true: the one Path gives and, for a folder of an earlier version, the ID
// itself.
func Names(ids map[string]bool) map[string]bool {
	const perID = 2
	names := make(map[string]bool, perID*len(ids))
	for id, in := range ids {
		if in && oneName(id) {
			names[fsname.Encode(id)], names[id] = true, true
		}
	}
	return names
}

// oneName reports whether id can name one file of a folder.
func oneName(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, `/\`)
}
