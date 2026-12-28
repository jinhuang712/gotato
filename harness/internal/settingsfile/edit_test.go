package settingsfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/internal/filelock"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// heldFor is how long a test watches a writer that must wait.
const heldFor = 100 * time.Millisecond

// to is a change that gives the text.
func to(text string) func([]byte) ([]byte, error) {
	return func([]byte) ([]byte, error) { return []byte(text), nil }
}

// at is the file at path, in its directory.
func at(path string) File { return In(filepath.Dir(path), filepath.Base(path)) }

// Many writers of one file, each with a lock of its own as a process has,
// lose no change.
func TestWritersAtOnceLoseNoChange(t *testing.T) {
	t.Parallel()
	const writers = 40
	path := filepath.Join(t.TempDir(), "file.json")
	var wg sync.WaitGroup
	for i := range writers {
		wg.Go(func() {
			err := at(path).Edit(func(text []byte) ([]byte, error) {
				d, err := parse(text)
				if err != nil {
					return nil, err
				}
				err = d.Set(i, strconv.Itoa(i))
				return d.Text(), err
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(objectAt(raw, 0).members); got != writers {
		t.Errorf("the file holds %d of %d changes", got, writers)
	}
}

// An edit leaves the file whole and the person's only, whatever the old one's
// mode was, in a directory that is the person's only when it made it.
func TestAnEditLeavesAPrivateFile(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "made")
	path := filepath.Join(dir, "file")
	if err := at(path).Edit(to("first")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := at(path).Edit(to("new")); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "new" {
		t.Errorf("file = %q, %v", got, err)
	}
	for name, want := range map[string]os.FileMode{dir: 0o700, path: 0o600, filepath.Join(dir, lockName): 0o600} {
		if info, err := os.Stat(name); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != want {
			t.Errorf("mode of %s = %v, %v; want %v", name, info.Mode().Perm(), err, want)
		}
	}
}

// An error leaves the file as it was, with no temporary file beside it, and
// says what could not be done.
func TestAnErrorLeavesTheFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path, taken := filepath.Join(dir, "file"), filepath.Join(dir, "taken")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("refused")
	if err := at(path).Edit(func([]byte) ([]byte, error) { return []byte("new"), refused }); err != refused {
		t.Errorf("Edit = %v, want the error of the change as it is", err)
	}
	if err := os.MkdirAll(filepath.Join(taken, "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := at(taken).Edit(to("new")); err == nil || !strings.HasPrefix(err.Error(), "settings: read "+taken+": ") {
		t.Errorf("Edit of a directory = %v", err)
	}
	if err := at(filepath.Join(path, "sub", "x")).Edit(to("new")); err == nil || !strings.HasPrefix(err.Error(), "settings: make "+filepath.Join(path, "sub")+": ") {
		t.Errorf("Edit under a file = %v", err)
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "old" {
		t.Errorf("file = %q, %v", raw, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 3 {
		t.Errorf("the directory holds %v, want the file, the directory and the lock alone", entries)
	}
}

// A directory in the place of the lock file refuses the edit by its name.
func TestAnEditNamesTheLockItCannotOpen(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	lock := filepath.Join(dir, lockName)
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := at(filepath.Join(dir, "file")).Edit(to("new")); err == nil || !strings.HasPrefix(err.Error(), "settings: open lock: open "+lock) {
		t.Errorf("Edit = %v", err)
	}
}

// An edit waits for the peer that holds the lock.
func TestAnEditWaitsForThePeerThatHoldsTheLock(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "file")
	release, err := filelock.Acquire(filepath.Join(dir, lockName), fileMode)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- at(path).Edit(to("mine")) }()
	select {
	case err := <-done:
		t.Fatalf("Edit returned %v while a peer held the lock", err)
	case <-time.After(heldFor):
	}
	release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(path); string(raw) != "mine" {
		t.Errorf("file = %q, want the edit", raw)
	}
}

// The files below a directory are changed under the one lock of the directory,
// and nothing is left beside them.
func TestAFileBelowTheDirectoryIsChangedUnderItsLock(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f := In(dir, filepath.Join("taxes", "file.json"))
	if err := f.Edit(to("new")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, lockName)); err != nil {
		t.Errorf("the lock: %v", err)
	}
	if err := f.SetAside("file.old"); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Dir(f.Path()))
	if err != nil || len(entries) != 1 || entries[0].Name() != "file.old" {
		t.Errorf("the directory of the file holds %v, %v, want the file set aside alone", entries, err)
	}
	if err := f.SetAside("file.old"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("SetAside of no file = %v", err)
	}
	if err := (File{}).SetAside("x"); !errors.Is(err, ErrNoDir) {
		t.Errorf("SetAside with no directory = %v", err)
	}
}

// A change that changes nothing leaves the file alone, so it asks for no right
// to write.
func TestAnEditThatChangesNothingWritesNothing(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte("same"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := at(path).Edit(to("same")); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(path); err != nil || !os.SameFile(before, after) {
		t.Errorf("the file was replaced: %v", err)
	}
}

// linked is the File at path, made a link to target, or a skip of the test where
// the system lets nobody make one.
func linked(t *testing.T, target, path string) File {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	return at(path)
}

// Two paths to one file are changed one at a time, by links or not, also when no
// file is there yet, and the link stays.
func TestPathsToOneFileAreChangedInTurn(t *testing.T) {
	t.Parallel()
	for name, other := range map[string]func(t *testing.T, root, kept string) File{
		"another link": func(t *testing.T, root, kept string) File {
			t.Helper()
			return linked(t, kept, filepath.Join(root, "other", "file"))
		},
		"the file itself":            func(_ *testing.T, _, kept string) File { return at(kept) },
		"the file below a directory": func(_ *testing.T, root, _ string) File { return In(root, filepath.Join("kept", "file")) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			kept := filepath.Join(root, "kept", "file")
			if err := os.Mkdir(filepath.Dir(kept), dirMode); err != nil {
				t.Fatal(err)
			}
			link, other := linked(t, kept, filepath.Join(root, "link", "file")), other(t, root, kept)
			began, done := make(chan struct{}), make(chan error, 1)
			err := link.Edit(func([]byte) ([]byte, error) {
				go func() {
					done <- other.Edit(func(text []byte) ([]byte, error) { close(began); return append(text, " second"...), nil })
				}()
				select {
				case <-began:
					t.Error("the second change began in the middle of the first")
				case <-time.After(heldFor):
				}
				return []byte("first"), nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := testkit.Receive(t, "the second change", done); err != nil {
				t.Fatal(err)
			}
			if raw, err := os.ReadFile(kept); err != nil || string(raw) != "first second" {
				t.Errorf("file = %q, %v, want both changes", raw, err)
			}
			if target, err := os.Readlink(link.Path()); err != nil || target != kept {
				t.Errorf("the link leads to %q, %v, want %q", target, err, kept)
			}
		})
	}
}

// A link that leads to no place for a file refuses an edit, and can still be set
// aside.
func TestALinkThatLeadsNowhereCanBeSetAside(t *testing.T) {
	t.Parallel()
	for name, target := range map[string]string{"a missing directory": filepath.Join("missing", "file"), "itself": "file"} {
		dir := t.TempDir()
		f := linked(t, target, filepath.Join(dir, "file"))
		if err := f.Edit(to("new")); err == nil {
			t.Errorf("a link to %s was edited", name)
		}
		if err := f.SetAside("aside"); err != nil {
			t.Errorf("SetAside of a link to %s = %v", name, err)
		}
		if got, err := os.Readlink(filepath.Join(dir, "aside")); err != nil || got != target {
			t.Errorf("the link to %s leads to %q, %v", name, got, err)
		}
	}
}

// A directory that takes no lock is locked by one file in the cache, whatever
// path leads there. Any other error of the lock is returned, and so is that of a
// cache that is not there.
func TestACachedLockStandsInForADirectoryThatTakesNone(t *testing.T) {
	inCache := func(cache string) {
		for _, name := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
			t.Setenv(name, cache)
		}
	}
	lock := func(dir string, why error) (func(), error) {
		return lockTarget(dir, func(d *os.File) (func(), error) { return nil, errors.Join(d.Close(), why) })
	}
	inCache(t.TempDir())
	dir := t.TempDir()
	file, err := cachedLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dir, linked(t, dir, filepath.Join(t.TempDir(), "link")).Path()} {
		release, err := lock(path, errors.ErrUnsupported)
		if err != nil {
			t.Fatal(err)
		}
		peer, err := filelock.TryAcquire(file, fileMode)
		release()
		if err != nil || peer != nil {
			t.Errorf("a peer took the lock of %s while it was held: %v, %v", path, peer != nil, err)
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Errorf("the directory holds %v, %v, want nothing", entries, err)
	}
	if runtime.GOOS != "windows" {
		if _, err := lock(dir, fs.ErrPermission); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("a lock that is refused = %v, want its error", err)
		}
	}
	inCache("")
	if _, err := lock(dir, errors.ErrUnsupported); err == nil {
		t.Error("with no cache the change went on with no lock")
	}
}
