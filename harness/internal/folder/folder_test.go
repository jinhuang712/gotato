package folder

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAFolderHasOneRealPath(t *testing.T) {
	t.Parallel()
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	file := filepath.Join(real, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, asked := range []string{real, link, link + "/."} {
		if got, err := Resolve(asked); err != nil || got != real {
			t.Errorf("Resolve(%q) = %q, %v, want %q", asked, got, err, real)
		}
	}
	for _, asked := range []string{file, filepath.Join(real, "gone")} {
		if got, err := Resolve(asked); err == nil {
			t.Errorf("Resolve(%q) = %q, want an error", asked, got)
		}
	}
	for path, want := range map[string]string{
		link:                              real,
		filepath.Join(link, "gone", "it"): filepath.Join(real, "gone", "it"),
		"":                                "",
		"tenant://a":                      "tenant://a",
	} {
		if got := Real(path); got != want {
			t.Errorf("Real(%q) = %q, want %q", path, got, want)
		}
	}
}
