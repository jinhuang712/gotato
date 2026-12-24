package sessiondir

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// keepOnly returns a prepare whose Sweep keeps the folders of ids.
func keepOnly(ids ...string) func() (func(string) bool, error) {
	set := map[string]bool{}
	for _, id := range ids {
		set[id] = true
	}
	return func() (func(string) bool, error) {
		names := Names(set)
		return func(dir string) bool { return names[filepath.Base(dir)] }, nil
	}
}

func there(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func mustMake(t *testing.T, d *Dirs, id string) string {
	t.Helper()
	dir, err := d.Make(id)
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// Two IDs that differ in case alone have a folder each, and an ID that is not
// one name has none.
func TestPathGivesEachIDAFolder(t *testing.T) {
	d := New(t.TempDir())
	if mustMake(t, d, "Project") == mustMake(t, d, "project") {
		t.Error("two IDs share a folder")
	}
	for _, id := range []string{"", ".", "..", "a/b", `a\b`} {
		if dir, err := d.Path(id); err == nil {
			t.Errorf("Path(%q) = %s, want an error", id, dir)
		}
		if err := d.Remove(id); err == nil {
			t.Errorf("Remove(%q) succeeded", id)
		}
	}
}

// A file is of another Session when it lies in another folder of the root, by
// whatever name the root is reached.
func TestOfAnotherTellsAFileOfAnotherFolder(t *testing.T) {
	root := filepath.Join(t.TempDir(), "root")
	d := New(root)
	mine, theirs := mustMake(t, d, "Mine"), mustMake(t, d, "theirs")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{
		filepath.Join(theirs, "f"):                      true,
		filepath.Join(link, filepath.Base(theirs), "f"): true,
		filepath.Join(mine, "f"):                        false,
		filepath.Join(root, "Mine", "f"):                false,
		filepath.Join(root, "f"):                        false,
		filepath.Join(t.TempDir(), "theirs", "f"):       false,
	} {
		if got := d.OfAnother("Mine", path); got != want {
			t.Errorf("OfAnother(%s) = %v, want %v", path, got, want)
		}
	}
}

// Sweep removes what nobody keeps. It leaves the folder an earlier version
// named with the ID itself, a file that is no folder, and a folder that was
// made while the Sessions were listed.
func TestSweepRemovesWhatNobodyKeeps(t *testing.T) {
	root := t.TempDir()
	d := New(root)
	orphan, kept, reused := mustMake(t, d, "orphan"), mustMake(t, d, "Kept"), mustMake(t, d, "reused")
	old, file := filepath.Join(root, "Old"), filepath.Join(root, "file")
	if err := errors.Join(os.Mkdir(old, mode), os.WriteFile(file, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	keep := keepOnly("Kept", "Old")
	err := d.Sweep(func() (func(string) bool, error) {
		mustMake(t, d, "reused")
		return keep()
	})
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{orphan: false, kept: true, reused: true, old: true, file: true} {
		if got := there(path); got != want {
			t.Errorf("%s is there = %v, want %v", path, got, want)
		}
	}
	if _, in := d.made["orphan"]; in {
		t.Error("a folder that was swept is still counted")
	}
}

// A list of Sessions that failed removes nothing, and a root that cannot be
// read is an error, while one that does not exist is not.
func TestSweepSaysWhatStoppedIt(t *testing.T) {
	d := New(t.TempDir())
	dir := mustMake(t, d, "a")
	broken := errors.New("no list")
	if err := d.Sweep(func() (func(string) bool, error) { return nil, broken }); !errors.Is(err, broken) || !there(dir) {
		t.Errorf("Sweep = %v, and the folder is there = %v", err, there(dir))
	}
	never := func() (func(string) bool, error) {
		t.Error("the Sessions were listed for no folder")
		return nil, broken
	}
	if err := New(filepath.Join(t.TempDir(), "missing")).Sweep(never); err != nil {
		t.Errorf("Sweep of no root: %v", err)
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := New(file).Sweep(never); err == nil {
		t.Error("Sweep of a root that is no folder succeeded")
	}
}
