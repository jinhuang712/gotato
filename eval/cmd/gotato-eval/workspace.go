package main

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jinhuang712/gotato/eval/task"
)

// newWorkspace makes a temporary folder holding a copy of the task's files,
// and returns its path with symbolic links resolved, as the agent sees it.
func newWorkspace(t task.Task) (string, error) {
	dir, err := os.MkdirTemp("", "gotato-eval-"+t.ID+"-")
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	if err := copyTree(t.Files(), dir); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

// ownerAccess is the access to a copied folder that the owner always has, so
// a folder the task keeps read-only can still be filled.
const ownerAccess fs.FileMode = 0o700

// copyTree copies the files and folders under src into dst, keeping their
// modes.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm()|ownerAccess)
		}
		return copyFile(path, target, info.Mode().Perm())
	})
}

// copyFile copies one file with its mode.
func copyFile(src, dst string, mode fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
