package main

import (
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/jinhuang712/gotato/eval/task"
	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models/catalog"
)

// headlessCommand is the folder, under the repository, of the harness's
// headless command; finding it finds the repository.
const headlessCommand = "harness/cmd/gotato-run"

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
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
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

// repoRoot is the repository the command runs in: the nearest folder, from
// the current one up, that holds the headless command. It is empty outside
// the repository.
func repoRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, headlessCommand)); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// baseEnv is the setting every trial of a run records: the machine, the
// repository's commit and the rates.
func baseEnv(root string, rates catalog.Rates) trace.Env {
	return trace.Env{OS: runtime.GOOS, Arch: runtime.GOARCH, Commit: commitOf(root), Rates: &rates}
}

// commitOf is the commit checked out in root, or empty when it cannot be
// read.
func commitOf(root string) string {
	if root == "" {
		return ""
	}
	out, err := exec.Command("git", "-C", root, "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
