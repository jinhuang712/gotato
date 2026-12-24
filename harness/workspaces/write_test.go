package workspaces

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/promptfile"
)

// A change of the rules carries the text it started from, and is refused as
// a conflict when the file says something else by now.
func TestRulesChangeNeedsTheTextItStartedFrom(t *testing.T) {
	d := newDesk(t)
	info := d.create(t, "Taxes")
	change := func(from, text string) error {
		_, err := d.Change(info.ID, contract.ChangeWorkspace{Rules: &contract.ChangeRules{From: from, Text: text}})
		return err
	}
	if err := change("", "Keep receipts.\n"); err != nil {
		t.Fatal(err)
	}
	if got := d.file(t, info.ID, "AGENTS.md"); got != "Keep receipts.\n" {
		t.Errorf("AGENTS.md = %q", got)
	}
	d.write(t, info.ID, "AGENTS.md", "The Agent wrote this.\n")
	if err := change("Keep receipts.\n", "The person's text\n"); !errors.Is(err, ErrConflict) {
		t.Errorf("a change from an old text: %v, want ErrConflict", err)
	}
	if got := d.file(t, info.ID, "AGENTS.md"); got != "The Agent wrote this.\n" {
		t.Errorf("a refused change wrote the file: %q", got)
	}
	name := "Renamed"
	_, err := d.Change(info.ID, contract.ChangeWorkspace{Name: &name, Rules: &contract.ChangeRules{From: "stale", Text: "x"}})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("a conflict beside a rename: %v", err)
	}
	if got, _ := d.Get(info.ID); got.Name != "Taxes" {
		t.Errorf("a conflict still renamed the Workspace to %q", got.Name)
	}
	if err := change("The Agent wrote this.\n", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(info.Dir, "AGENTS.md")); !os.IsNotExist(err) {
		t.Errorf("empty rules left the file: %v", err)
	}
	if err := change("", strings.Repeat("x", promptfile.MaxBytes+1)); !errors.Is(err, ErrInvalid) {
		t.Errorf("long rules: %v, want ErrInvalid", err)
	}
	if got, _ := d.Get(info.ID); got.Name != "Taxes" {
		t.Errorf("name = %q", got.Name)
	}
}

// Rules that the person keeps in a file elsewhere are changed there: the link
// stays, and so does the file's mode.
func TestRulesBehindALinkAreChangedWhereTheyAre(t *testing.T) {
	d := newDesk(t)
	info := d.create(t, "Taxes")
	shared := filepath.Join(t.TempDir(), "shared.md")
	if err := os.WriteFile(shared, []byte("Old.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(info.Dir, "AGENTS.md")
	if err := os.Symlink(shared, path); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	if _, err := d.Change(info.ID, contract.ChangeWorkspace{Rules: &contract.ChangeRules{From: "Old.\n", Text: "New.\n"}}); err != nil {
		t.Fatal(err)
	}
	if to, err := os.Readlink(path); err != nil || to != shared {
		t.Errorf("AGENTS.md leads to %q, %v; want the shared file", to, err)
	}
	raw, err := os.ReadFile(shared)
	if err != nil || string(raw) != "New.\n" {
		t.Errorf("the shared file holds %q, %v", raw, err)
	}
	if stat, err := os.Stat(shared); err != nil || runtime.GOOS != "windows" && stat.Mode().Perm() != 0o600 {
		t.Errorf("the shared file's mode = %v, %v; want the 0600 it had", stat.Mode().Perm(), err)
	}
}

// A write leaves the file whole with the mode it had, 0644 when it is new, or
// names the file and leaves no temporary file beside it.
func TestWriteWholeReplacesTheFileOrLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file.json")
	if err := os.WriteFile(path, []byte("a longer old text"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeWhole(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "new" {
		t.Errorf("file = %q, %v", got, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("file mode = %v, want the 0600 it had", info.Mode().Perm())
	}
	fresh := filepath.Join(t.TempDir(), "fresh.json")
	if err := writeWhole(fresh, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(fresh); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o644 {
		t.Errorf("a new file's mode = %v, %v; want 0644", info.Mode().Perm(), err)
	}

	// A directory that holds something is never renamed over.
	taken := filepath.Join(dir, "taken")
	if err := os.MkdirAll(filepath.Join(taken, "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeWhole(taken, []byte("new")); err == nil || !strings.HasPrefix(err.Error(), "workspaces: write "+taken+": ") {
		t.Errorf("writeWhole over a directory = %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("the directory holds %v, want the file and the directory alone", entries)
	}

	// It makes no directory.
	missing := filepath.Join(dir, "missing", "x")
	if err := writeWhole(missing, nil); !errors.Is(err, fs.ErrNotExist) || !strings.HasPrefix(err.Error(), "workspaces: write "+missing+": ") {
		t.Errorf("writeWhole into a missing directory = %v", err)
	}
}

// A change that names several folders that cannot stand says what is wrong with
// each.
func TestARefusedChangeNamesEveryBadFolder(t *testing.T) {
	t.Parallel()
	_, err := newDesk(t).Create(contract.NewWorkspace{Name: "Taxes", Folders: []string{"one", "two"}})
	if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), `"one"`) || !strings.Contains(err.Error(), `"two"`) {
		t.Errorf("err = %v, want both folders", err)
	}
}
