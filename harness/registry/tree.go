package registry

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/jinhuang712/gotato/harness/internal/folder"
)

var (
	// errAbsent is for a path where no file is.
	errAbsent = errors.New("is not there")
	// errLeadsOut is for a link out of the folder it lies in.
	errLeadsOut = errors.New("is a link that leads out of the folder, so it is not read")
)

// tree is a folder whose files are read for the Agent.
type tree struct {
	dir string
	// own is set for a folder the person keeps for Gotato, whose links they made
	// themselves: such a link is followed wherever it leads.
	own bool
}

// place is where path, a file or a folder of t, really lies: rel below base.
//
// [SECURITY] a repository may hold a link to a file of the person's, such as one with their keys, and what is read here goes to the provider.
func (t tree) place(path string) (base, rel string, err error) {
	end, err := filepath.EvalSymlinks(path)
	// A path through a file that is no folder leads to no file either, such as to a skill below a README.md.
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return "", "", errAbsent
	}
	if err != nil {
		return "", "", err
	}
	if t.own {
		return filepath.Dir(end), filepath.Base(end), nil
	}
	base = folder.Real(t.dir)
	rel, err = filepath.Rel(base, end)
	if err != nil || !filepath.IsLocal(rel) {
		return "", "", errLeadsOut
	}
	return base, rel, nil
}

// read is the whole text of the file at path, however long it is, or errAbsent
// when none is there.
func (t tree) read(path string) (string, error) {
	base, rel, err := t.place(path)
	if err != nil {
		return "", err
	}
	// [SECURITY] a link that takes the place of the file after the look does not lead out of the root.
	root, err := os.OpenRoot(base)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	info, err := root.Stat(rel)
	if err != nil {
		return "", err
	}
	// [LIVENESS] opening a pipe waits for someone to write to it.
	if !info.Mode().IsRegular() {
		return "", errAbsent
	}
	f, err := root.Open(rel)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	text, err := io.ReadAll(f)
	return string(text), err
}

// entries are those of the folder at path, or errAbsent when none is there.
func (t tree) entries(path string) ([]os.DirEntry, error) {
	base, rel, err := t.place(path)
	if err != nil {
		return nil, err
	}
	return os.ReadDir(filepath.Join(base, rel))
}
