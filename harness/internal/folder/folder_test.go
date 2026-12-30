package folder

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestAFolderHasOneRealPath(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, asked := range []string{dir, link, link + "/."} {
		if got, err := Resolve(asked); err != nil || got != dir {
			t.Errorf("Resolve(%q) = %q, %v, want %q", asked, got, err, dir)
		}
	}
	for _, asked := range []string{file, filepath.Join(dir, "gone")} {
		if got, err := Resolve(asked); err == nil {
			t.Errorf("Resolve(%q) = %q, want an error", asked, got)
		}
	}
	for path, want := range map[string]string{
		link:                              dir,
		filepath.Join(link, "gone", "it"): filepath.Join(dir, "gone", "it"),
		"":                                "",
		"tenant://a":                      "tenant://a",
	} {
		if got := Real(path); got != want {
			t.Errorf("Real(%q) = %q, want %q", path, got, want)
		}
	}
}

// A folder written in letters of another case is the same folder where the file
// system says so.
func TestAFolderIsNamedAsItWasMade(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(Real(t.TempDir()), "Made")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// More names than are read at a time, on both sides of it.
	for i := range 2*namesAtOnce + 10 {
		if err := os.WriteFile(filepath.Join(filepath.Dir(dir), fmt.Sprint(i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	typed := filepath.Join(filepath.Dir(dir), "mADE")
	if _, err := os.Stat(typed); err != nil {
		t.Skip("this file system keeps the cases apart")
	}
	if got, err := Resolve(typed); err != nil || got != dir {
		t.Errorf("Resolve(%q) = %q, %v, want %q", typed, got, err, dir)
	}
}
