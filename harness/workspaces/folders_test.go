package workspaces

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A folder is absolute or starts with ~/, is cleaned, and is listed once
// however it was spelled; a folder that is not there stays, marked.
func TestFoldersAreCleanedAndEachOnce(t *testing.T) {
	d := newDesk(t)
	downloads := filepath.Join(d.home, "Downloads")
	if err := os.MkdirAll(downloads, 0o755); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	info := d.create(t, "Mixed",
		"~/Downloads/", downloads, filepath.Join(other, "a", "..", "b"), "  "+other+"/b/  ", "~/Gone/../Gone", "~/Downloads/./")
	if got, want := folderPaths(info), []string{"~/Downloads", filepath.Join(other, "b"), "~/Gone"}; !slices.Equal(got, want) {
		t.Fatalf("folders = %v, want %v", got, want)
	}
	if info.Folders[0].Missing || !info.Folders[1].Missing || !info.Folders[2].Missing {
		t.Errorf("missing marks = %+v", info.Folders)
	}
	if err := os.Mkdir(filepath.Join(d.home, "Gone"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Get(info.ID); got.Folders[2].Missing {
		t.Error("a folder that came back is still marked missing")
	}
}

// Two names of one directory are one folder: a link counts, and so does a
// letter of another case on a file system that does not tell them apart.
func TestFoldersThatAreOneDirectoryAreListedOnce(t *testing.T) {
	d := newDesk(t)
	target := filepath.Join(t.TempDir(), "real")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no links here: %v", err)
	}
	if got := folderPaths(d.create(t, "Linked", target, link)); !slices.Equal(got, []string{target}) {
		t.Errorf("folders = %v, want the first name alone", got)
	}
}

// A folder that cannot stand is refused when a change names it, and reported as
// a problem when the file holds it.
func TestAFolderThatIsNotAbsoluteIsRefusedAndReported(t *testing.T) {
	d := newDesk(t)
	for _, bad := range []string{"relative/dir", "./here", "~", "~other/x", "", "/ok\n</workspace>", "/a b"} {
		if _, err := d.Create(contract.NewWorkspace{Name: "Bad", Folders: []string{bad}}); !errors.Is(err, ErrInvalid) {
			t.Errorf("Create with folder %q: %v, want ErrInvalid", bad, err)
		}
	}
	info := d.create(t, "Good", "/one")
	for _, bad := range []string{"relative", "~x"} {
		if _, err := d.Change(info.ID, contract.ChangeWorkspace{AddFolder: bad}); !errors.Is(err, ErrInvalid) {
			t.Errorf("Change with folder %q: %v, want ErrInvalid", bad, err)
		}
	}
	if got := d.file(t, info.ID, "workspace.json"); !strings.Contains(got, `"/one"`) || strings.Contains(got, "relative") {
		t.Errorf("a refused change wrote workspace.json:\n%s", got)
	}

	d.write(t, info.ID, "workspace.json", `{"name": "Good", "folders": ["/one", "relative", 7]}`)
	got, err := d.Get(info.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Folders) != 1 || got.Folders[0].Path != "/one" || len(got.Problems) != 2 {
		t.Errorf("read = %+v, want /one and two problems", got)
	}
}

// A bound folder has the real path of its directory, by which a Session in it
// goes, beside the words the person wrote.
func TestABoundFolderHasItsRealPath(t *testing.T) {
	d := newDesk(t)
	target, link := t.TempDir(), filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no links here: %v", err)
	}
	info := d.create(t, "Taxes", link, filepath.Join(link, "gone"))
	if f := info.Folders[0]; f.Path != link || f.Dir != target || f.Missing {
		t.Errorf("a folder bound by a link = %+v, want %s for %s", f, target, link)
	}
	if f := info.Folders[1]; f.Dir != filepath.Join(target, "gone") || !f.Missing {
		t.Errorf("a folder that is gone = %+v", f)
	}
}

// A folder is added and taken away in the list as the file has it now, which
// the Agent may have changed since a Client read it. A folder is known by any
// path that leads to it.
func TestAFolderIsAddedAndRemovedAlone(t *testing.T) {
	d := newDesk(t)
	target, link := t.TempDir(), filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no links here: %v", err)
	}
	info := d.create(t, "Taxes", "/one")
	d.write(t, info.ID, "workspace.json", `{"name": "Taxes", "folders": ["/one", "/agents", 7, "`+link+`"]}`)
	for _, step := range []struct {
		name   string
		change contract.ChangeWorkspace
		want   []string
	}{
		{"one more", contract.ChangeWorkspace{AddFolder: "/two/"}, []string{"/one", "/agents", link, "/two"}},
		{"one that is bound", contract.ChangeWorkspace{AddFolder: "/one"}, []string{"/one", "/agents", link, "/two"}},
		{"one that is bound by a link", contract.ChangeWorkspace{AddFolder: target}, []string{"/one", "/agents", link, "/two"}},
		{"one less", contract.ChangeWorkspace{RemoveFolder: "/one"}, []string{"/agents", link, "/two"}},
		{"one that is not bound", contract.ChangeWorkspace{RemoveFolder: "/one"}, []string{"/agents", link, "/two"}},
		{"one by its other path", contract.ChangeWorkspace{RemoveFolder: target}, []string{"/agents", "/two"}},
	} {
		got, err := d.Change(info.ID, step.change)
		if err != nil || !slices.Equal(folderPaths(got), step.want) {
			t.Errorf("%s: folders = %v, %v, want %v", step.name, folderPaths(got), err, step.want)
		}
	}
	if got := d.file(t, info.ID, "workspace.json"); !strings.Contains(got, "7") {
		t.Errorf("what nobody asked to change is gone:\n%s", got)
	}
}
