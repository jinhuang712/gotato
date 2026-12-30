package sandbox

import (
	"fmt"
	"io/fs"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func leaveNone(string) bool { return false }

// oneByOne is what takeSnapshot gives, by the walk of the standard library.
func oneByOne(t *testing.T, dir string, skip func(string) bool) snapshot {
	t.Helper()
	files := snapshot{}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case entry.IsDir() && (skipDir(entry.Name()) || skip(path)):
			return filepath.SkipDir
		case entry.Type().IsRegular() && !skipFile(entry.Name()):
			info, err := entry.Info()
			if err != nil {
				return err
			}
			files[path] = fileStamp{size: info.Size(), mod: info.ModTime().UnixNano()}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// A walk of several folders at a time finds what a walk of one by one does,
// and its limit is exact.
func TestASnapshotHoldsEveryFile(t *testing.T) {
	t.Parallel()
	root, random := realDir(t), rand.New(rand.NewPCG(1, 2))
	dirs := []string{root}
	for i := range 400 {
		dir := dirs[random.IntN(len(dirs))]
		switch name := filepath.Join(dir, fmt.Sprint(i)); i % 8 {
		case 0, 1:
			writeFile(t, filepath.Join(name, "first"), "x")
			dirs = append(dirs, name)
		case 2:
			writeFile(t, filepath.Join(dir, ".git", name[len(dir):]), "x")
		case 3:
			writeFile(t, name+".pyc", "x")
		case 4:
			if err := os.Symlink(root, name); err != nil {
				t.Skipf("symlink unavailable: %v", err)
			}
		default:
			writeFile(t, name, fmt.Sprint("file ", i))
		}
	}
	left := dirs[3]
	skip := func(dir string) bool { return dir == left }
	want := oneByOne(t, root, skip)
	if len(want) < 100 {
		t.Fatalf("the tree has %d files, want more to find", len(want))
	}
	if got := takeSnapshot(root, skip, len(want)); !maps.Equal(got, want) {
		t.Errorf("found %d files, want the %d of a walk one by one", len(got), len(want))
	}
	if got := takeSnapshot(root, skip, len(want)-1); got != nil {
		t.Errorf("found %d files past the limit, want nil", len(got))
	}
	if got := takeSnapshot(left, skip, len(want)); len(got) != 0 {
		t.Errorf("found %d files in a folder that is left out, want none", len(got))
	}
}

// A file that is as it was is not read again for the next command, and one that
// changed is.
func TestASnapshotKeepsTheHashesItHas(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	dir := realDir(t)
	same, other := filepath.Join(dir, "same"), filepath.Join(dir, "other")
	writeFile(t, same, "one")
	writeFile(t, other, "one")
	track := tracker{limit: 10}
	first := track.before(dir, leaveNone)
	if first[same].sum == nil || first[other].sum == nil {
		t.Fatalf("snapshot = %+v, want both files hashed", first)
	}
	later := time.Now().Add(time.Second)
	writeFile(t, other, "two")
	if err := os.Chtimes(other, later, later); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(same, 0); err != nil {
		t.Fatal(err)
	}
	second := track.before(dir, leaveNone)
	if second[same].sum != first[same].sum {
		t.Error("a file that is as it was lost the hash it had")
	}
	if sum := second[other].sum; sum == nil || *sum == *first[other].sum {
		t.Error("a file that changed has its old hash, or none")
	}
}

// The files changed last are hashed when there are more than the budget has
// room for: those are the ones a person or an Agent works on.
func TestASnapshotHashesTheFilesChangedLast(t *testing.T) {
	t.Parallel()
	dir, began := realDir(t), time.Now()
	for i := range maxHashFiles + 20 {
		path := filepath.Join(dir, fmt.Sprintf("%04d", i))
		writeFile(t, path, "x")
		at := began.Add(time.Duration(i) * time.Second)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	var bare []string
	files := (&tracker{limit: 10_000}).before(dir, leaveNone)
	for path, file := range files {
		if file.sum == nil {
			bare = append(bare, filepath.Base(path))
		}
	}
	slices.Sort(bare)
	if len(bare) != 20 || bare[0] != "0000" || bare[19] != "0019" {
		t.Errorf("without a hash are %v, want the 20 files changed first", bare)
	}
}

// A folder past the limit costs its walk once and not before every command, and
// counts again after a while.
func TestAFolderPastTheLimitIsLeftAlone(t *testing.T) {
	t.Parallel()
	dir, track := realDir(t), tracker{limit: 1}
	writeFile(t, filepath.Join(dir, "a"), "x")
	writeFile(t, filepath.Join(dir, "b"), "x")
	walks := 0
	count := func(string) bool { walks++; return false }
	for range 3 {
		if got := track.before(dir, count); got != nil {
			t.Fatalf("snapshot = %v, want nil past the limit", got)
		}
	}
	if walks != 1 {
		t.Errorf("walked %d times, want once", walks)
	}
	if err := os.Remove(filepath.Join(dir, "b")); err != nil {
		t.Fatal(err)
	}
	track.keep(dir, knownFolder{full: time.Now().Add(-fullRest)})
	if got := track.before(dir, count); len(got) != 1 {
		t.Errorf("snapshot = %v after the rest, want the file that is left", got)
	}
}
