package rules

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	dirMode  = 0o755
	fileMode = 0o644
)

// openDir is a rules directory that is open. All it reads and writes is inside
// root, whatever a link in it says.
type openDir struct {
	Dir

	root *os.Root
}

// open opens the rules directory, or returns ErrNotFound when it is not there.
func (d Dir) open() (*openDir, error) {
	root, err := os.OpenRoot(d.source)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, at(d.source, err)
	}
	return d.enter(root, openSubdir)
}

// make opens the rules directory, and makes what is missing of it. The folder of
// a workspace has to be there.
func (d Dir) make() (*openDir, error) {
	if d.layer == LayerGlobal {
		if err := os.MkdirAll(d.source, dirMode); err != nil {
			return nil, at(d.source, err)
		}
	}
	if info, err := os.Stat(d.source); err != nil || !info.IsDir() {
		return nil, at(d.source, invalid("is not a directory"))
	}
	root, err := os.OpenRoot(d.source)
	if err != nil {
		return nil, at(d.source, err)
	}
	return d.enter(root, func(parent *os.Root, name string) (*os.Root, error) {
		if err := parent.Mkdir(name, dirMode); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		return openSubdir(parent, name)
	})
}

// enter goes from the folder root down to its rules directory with step.
func (d Dir) enter(root *os.Root, step func(parent *os.Root, name string) (*os.Root, error)) (*openDir, error) {
	path := d.source
	for _, name := range d.parts() {
		path = filepath.Join(path, name)
		next, err := step(root, name)
		_ = root.Close()
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, at(path, err)
		}
		root = next
	}
	return &openDir{Dir: d, root: root}, nil
}

// openSubdir opens the directory name in parent.
//
// [SECURITY] a repository may hold a link in the place of the directory, and swap it between the look and the opening, to have files elsewhere read or written.
func openSubdir(parent *os.Root, name string) (*os.Root, error) {
	seen, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if err := refuseLink(seen); err != nil {
		return nil, err
	}
	if !seen.IsDir() {
		return nil, invalid("is not a directory")
	}
	next, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	opened, err := next.Stat(".")
	if err == nil && !os.SameFile(seen, opened) {
		err = invalid("changed while it was opened")
	}
	if err != nil {
		_ = next.Close()
		return nil, err
	}
	return next, nil
}

// refuseLink refuses a file or a directory that is a symbolic link.
func refuseLink(info fs.FileInfo) error {
	if info.Mode()&os.ModeSymlink != 0 {
		return invalid("must not be a symlink")
	}
	return nil
}

func (d *openDir) close() { _ = d.root.Close() }
