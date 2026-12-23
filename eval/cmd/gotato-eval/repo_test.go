package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestTheRepositoryIsFoundFromAFolderInIt(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "harness", "cmd", "gotato")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	want, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := filepath.EvalSymlinks(string(currentRepo())); got != want {
		t.Errorf("currentRepo = %q, want %q", got, want)
	}
}

// Outside the repository a folder is the one a flag names, or an error that
// says so.
func TestAFolderOutsideTheRepository(t *testing.T) {
	if got, err := repo("").folder("named", tasksDir); err != nil || got != "named" {
		t.Errorf("a named folder is %q, %v", got, err)
	}
	if got, err := repo("").folder("", tasksDir); !errors.Is(err, errOutside) {
		t.Errorf("no folder named gave %q, %v", got, err)
	}
	if got, err := repo("/r").folder("", tasksDir); err != nil || got != "/r/eval/tasks" {
		t.Errorf("the repository's folder is %q, %v", got, err)
	}
}
