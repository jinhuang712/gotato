package registry

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// layout is a Global directory and a workspace, both empty, for one test.
type layout struct {
	global    string
	workspace string
}

func newLayout(t *testing.T) layout {
	t.Helper()
	root := t.TempDir()
	l := layout{global: filepath.Join(root, "global"), workspace: filepath.Join(root, "work")}
	for _, dir := range []string{l.global, l.workspace} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return l
}

func (l layout) registry() *Registry { return New(Config{GlobalDir: l.global}) }

// writeFile writes content at path, creating its directories.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// touch moves a file's modification time forward by step, so a change is
// seen however coarse the file system's clock is.
func touch(t *testing.T, path string, step int) {
	t.Helper()
	at := time.Date(2030, 1, 1, 0, 0, step, 0, time.UTC)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func skillFile(name, description, body string) string {
	front := "---\n"
	if name != "" {
		front += "name: " + name + "\n"
	}
	if description != "" {
		front += "description: " + description + "\n"
	}
	return front + "---\n" + body
}

func current(t *testing.T, r *Registry, workspace string) *Snapshot {
	t.Helper()
	snap, err := r.Current(workspace)
	if err != nil {
		t.Fatalf("Current: %v", err)
	}
	return snap
}
