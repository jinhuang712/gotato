package atomicfile

import (
	"os"
	"path/filepath"
	"testing"
)

// link makes a symbolic link at path to target, or skips the test where the
// system lets nobody make one.
func link(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
}

// textOf is what the file at path holds.
func textOf(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// A file that a person keeps elsewhere and links to is written where it is, and
// the link stays: relative, through another link, or to a file not there yet.
func TestWriteWritesWhereALinkLeads(t *testing.T) {
	t.Parallel()
	for name, lay := range map[string]func(t *testing.T, path, kept string){
		"absolute": func(t *testing.T, path, kept string) {
			t.Helper()
			link(t, kept, path)
		},
		"relative": func(t *testing.T, path, _ string) {
			t.Helper()
			link(t, filepath.Join("..", "kept", "file"), path)
		},
		"through another": func(t *testing.T, path, kept string) {
			t.Helper()
			link(t, kept, path+".between")
			link(t, path+".between", path)
		},
		"to no file yet": func(t *testing.T, path, kept string) {
			t.Helper()
			link(t, filepath.Join("..", "kept", "file"), path)
			if err := os.Remove(kept); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			path, kept := filepath.Join(root, "used", "file"), filepath.Join(root, "kept", "file")
			for _, dir := range []string{filepath.Dir(path), filepath.Dir(kept)} {
				if err := os.Mkdir(dir, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(kept, []byte("old"), 0o600); err != nil {
				t.Fatal(err)
			}
			lay(t, path, kept)
			if err := Write(path, []byte("new"), 0o600); err != nil {
				t.Fatal(err)
			}
			if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Errorf("the link became %v, %v", info.Mode(), err)
			}
			if got := textOf(t, kept); got != "new" {
				t.Errorf("the linked file holds %q, want the new text", got)
			}
			if entries, _ := os.ReadDir(filepath.Dir(kept)); len(entries) != 1 {
				t.Errorf("%d files beside the linked one, want it alone", len(entries))
			}
		})
	}
}

// A link that leads to itself is an error, and stays.
func TestWriteRefusesALoopOfLinks(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "file")
	link(t, path, path)
	if err := Write(path, []byte("new"), 0o600); err == nil {
		t.Error("a link to itself was written")
	}
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link became %v, %v", info.Mode(), err)
	}
}

func TestWritePreservesZeroModeWhileWriteNewUsesUmask(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	locked := filepath.Join(dir, "zero")
	if err := Write(locked, []byte("secret"), 0o000); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(locked)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o000 {
		t.Fatalf("Write with mode 0o000 got %o, want 0", info.Mode().Perm())
	}

	fresh := filepath.Join(dir, "fresh")
	if err := WriteNewIf(fresh, []byte("hello"), func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	fInfo, err := os.Stat(fresh)
	if err != nil {
		t.Fatal(err)
	}
	if fInfo.Mode().Perm()&0o600 != 0o600 {
		t.Fatalf("WriteNewIf mode = %o, want owner rw", fInfo.Mode().Perm())
	}
}
