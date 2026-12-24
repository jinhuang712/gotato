package workspaces

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/harness/contract"
)

// desk is a Store over a temporary configuration directory and home folder.
type desk struct {
	*Store

	global, home string
}

func newDesk(t *testing.T) desk {
	t.Helper()
	root := t.TempDir()
	d := desk{global: filepath.Join(root, "config"), home: filepath.Join(root, "home")}
	if err := os.MkdirAll(d.home, 0o755); err != nil {
		t.Fatal(err)
	}
	d.Store = New(Config{GlobalDir: d.global, Home: d.home})
	return d
}

func (d desk) create(t *testing.T, name string, folders ...string) contract.WorkspaceInfo {
	t.Helper()
	info, err := d.Create(contract.NewWorkspace{Name: name, Folders: folders})
	if err != nil {
		t.Fatalf("Create(%q): %v", name, err)
	}
	return info
}

// file reads a file of a Workspace.
func (d desk) file(t *testing.T, id, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(d.global, contract.WorkspacesDir, id, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (d desk) write(t *testing.T, id, name, text string) {
	t.Helper()
	path := filepath.Join(d.global, contract.WorkspacesDir, id, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// folderPaths are the paths of the folders of an info.
func folderPaths(info contract.WorkspaceInfo) []string {
	var out []string
	for _, f := range info.Folders {
		out = append(out, f.Path)
	}
	return out
}

// A Workspace is made in a directory named for it, with a workspace.json
// that says its name and its folders.
func TestCreateMakesTheDirectoryAndItsFile(t *testing.T) {
	d := newDesk(t)
	receipts := filepath.Join(d.home, "Receipts")
	info := d.create(t, "  Taxes   2026 ", "~/Receipts")
	if info.ID != "Taxes-2026" || info.Name != "Taxes 2026" || info.Dir != filepath.Join(d.global, "workspaces", "Taxes-2026") {
		t.Errorf("info = %+v", info)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(d.file(t, info.ID, "workspace.json")), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["name"] != "Taxes 2026" || len(doc) != 2 {
		t.Errorf("workspace.json = %v", doc)
	}
	if got := folderPaths(info); !slices.Equal(got, []string{"~/Receipts"}) || !info.Folders[0].Missing {
		t.Errorf("folders = %+v, want ~/Receipts, which is not there", info.Folders)
	}
	if w, ok := d.Find(info.Dir); !ok || w.Name != "Taxes 2026" || w.Folders[0].Dir != receipts {
		t.Errorf("Find = %+v, %v", w, ok)
	}
	if _, err := d.Create(contract.NewWorkspace{Name: " \n\t"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a blank name: %v, want ErrInvalid", err)
	}
	if _, err := d.Create(contract.NewWorkspace{Name: strings.Repeat("x", maxNameRunes+1)}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a long name: %v, want ErrInvalid", err)
	}
}

// A name becomes a directory name a person can read, and a taken one gets a
// number, also when only its case differs.
func TestTheIDIsTheNameAsADirectoryName(t *testing.T) {
	d := newDesk(t)
	cases := []struct{ name, id string }{
		{"Taxes", "Taxes"},
		{"Taxes", "Taxes-2"},
		{"taxes", "taxes-3"},
		{"Steuer & Erklärung: 2024!!", "Steuer-Erklärung-2024"},
		{"税务 2024", "税务-2024"},
		{"हिन्दी नोट", "हिन्दी-नोट"},
		{"!!! ???", "workspace"},
		{"../../etc/passwd", "etc-passwd"},
		{".hidden", "hidden"},
		{"CON", "CON-workspace"},
		{"lpt1", "lpt1-workspace"},
		{strings.Repeat("长", 70), strings.Repeat("长", maxIDRunes)},
	}
	for _, c := range cases {
		if got := d.create(t, c.name).ID; got != c.id {
			t.Errorf("Create(%q) made %q, want %q", c.name, got, c.id)
		}
	}
	for _, c := range cases {
		if !utf8.ValidString(c.id) || strings.ContainsAny(c.id, `/\:`) || strings.HasPrefix(c.id, ".") {
			t.Errorf("id %q is not safe", c.id)
		}
	}
}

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

// A folder that cannot stand is refused when a change names it, and
// reported as a problem when the file holds it.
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

// One workspace.json that cannot be read never hides the others, and only
// directories directly under the Workspaces directory with the file count.
func TestScanListsEveryWorkspaceByNameDespiteABrokenOne(t *testing.T) {
	d := newDesk(t)
	d.create(t, "Zebra")
	d.create(t, "apple")
	d.create(t, "Mango")
	d.write(t, "broken", "workspace.json", "{not json")
	d.write(t, "plain", "notes.txt", "a folder with no workspace.json")
	d.write(t, "gone", "workspace.removed.json", `{"name": "Gone"}`)
	d.write(t, ".hidden", "workspace.json", `{"name": "Hidden"}`)
	d.write(t, "nested/deeper", "workspace.json", `{"name": "Nested"}`)
	if err := os.WriteFile(filepath.Join(d.global, "workspaces", "file.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	list := d.List()
	var names []string
	for _, w := range list.Workspaces {
		names = append(names, w.Name)
	}
	if want := []string{"apple", "broken", "Mango", "Zebra"}; !slices.Equal(names, want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	broken := list.Workspaces[1]
	if len(broken.Problems) != 1 || !strings.Contains(broken.Problems[0], "does not parse") || broken.ID != "broken" {
		t.Errorf("broken = %+v", broken)
	}
	if list.Workspaces[0].Folders == nil || list.Workspaces[0].Problems != nil {
		t.Errorf("a good Workspace = %+v", list.Workspaces[0])
	}
}

// Only a directory directly under the Workspaces directory is a Workspace: a
// workspace.json in a cloned repository, a folder inside a Workspace, a link
// and a path that climbs out count for nothing.
func TestOnlyADirectlyContainedDirectoryIsAWorkspace(t *testing.T) {
	d := newDesk(t)
	info := d.create(t, "Real")
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "workspace.json"), []byte(`{"name": "Repo", "folders": ["/etc"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(info.Dir, "sub")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inside, "workspace.json"), []byte(`{"name": "Inside"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(d.global, "workspaces", "link")
	if err := os.Symlink(repo, link); err != nil {
		t.Skipf("no links here: %v", err)
	}
	for _, dir := range []string{repo, inside, link, filepath.Join(info.Dir, ".."), d.global, "relative", ""} {
		if w, ok := d.Find(dir); ok {
			t.Errorf("Find(%q) = %+v, want none", dir, w)
		}
	}
	if _, ok := d.Find(filepath.Join(info.Dir, ".", "")); !ok {
		t.Error("the directory of a Workspace, spelled with a dot, is not found")
	}
	for _, id := range []string{"link", "..", ".", "../config", "Real/sub", "/etc", `..\x`, "", ".hidden", "C:x"} {
		if _, err := d.Get(id); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get(%q): %v, want ErrNotFound", id, err)
		}
		if _, err := d.Change(id, contract.ChangeWorkspace{Name: new(string)}); !errors.Is(err, ErrNotFound) {
			t.Errorf("Change(%q): %v, want ErrNotFound", id, err)
		}
		if err := d.Remove(id); !errors.Is(err, ErrNotFound) {
			t.Errorf("Remove(%q): %v, want ErrNotFound", id, err)
		}
	}
	if got := d.List().Workspaces; len(got) != 1 {
		t.Errorf("listed %d Workspaces, want the one", len(got))
	}
	if data, _ := os.ReadFile(filepath.Join(repo, "workspace.json")); !strings.Contains(string(data), "Repo") {
		t.Error("a change reached through a link wrote outside the Workspaces directory")
	}
}

// A rename changes the name in the file and leaves the directory; the keys
// of workspace.json that the code does not know stay, and so does what a
// change does not give.
func TestChangeRenamesAndKeepsTheRest(t *testing.T) {
	d := newDesk(t)
	info := d.create(t, "Taxes", "/one")
	d.write(t, info.ID, "workspace.json", `{"name": "Taxes", "folders": ["/one", "relative"], "color": {"h": 3}}`)
	name := "Receipts"
	got, err := d.Change(info.ID, contract.ChangeWorkspace{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "Taxes" || got.Name != "Receipts" || got.Dir != info.Dir {
		t.Errorf("after the rename: %+v", got)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(d.file(t, info.ID, "workspace.json")), &doc); err != nil {
		t.Fatal(err)
	}
	if string(doc["color"]) != `{"h":3}` && !strings.Contains(string(doc["color"]), `"h": 3`) {
		t.Errorf("an unknown key was lost: %s", doc["color"])
	}
	if !strings.Contains(string(doc["folders"]), "relative") {
		t.Errorf("the folders a change did not give were rewritten: %s", doc["folders"])
	}

	got, err = d.Change(info.ID, contract.ChangeWorkspace{AddFolder: "~/a"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Receipts" || folderPaths(got)[len(got.Folders)-1] != "~/a" || !strings.Contains(d.file(t, info.ID, "workspace.json"), "relative") {
		t.Errorf("after a folder more: %+v", got)
	}
	if entries, _ := os.ReadDir(info.Dir); len(entries) != 1 {
		t.Errorf("the directory holds %d files after the writes, want workspace.json alone", len(entries))
	}
}

// A bound folder has the real path of its directory, by which a Session in it
// goes, beside the words the person wrote.
func TestABoundFolderHasItsRealPath(t *testing.T) {
	d := newDesk(t)
	real, link := t.TempDir(), filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("no links here: %v", err)
	}
	info := d.create(t, "Taxes", link, filepath.Join(link, "gone"))
	if f := info.Folders[0]; f.Path != link || f.Dir != real || f.Missing {
		t.Errorf("a folder bound by a link = %+v, want %s for %s", f, real, link)
	}
	if f := info.Folders[1]; f.Dir != filepath.Join(real, "gone") || !f.Missing {
		t.Errorf("a folder that is gone = %+v", f)
	}
}

// A folder is added and taken away in the list as the file has it now, which
// the Agent may have changed since a Client read it. A folder is known by any path
// that leads to it.
func TestAFolderIsAddedAndRemovedAlone(t *testing.T) {
	d := newDesk(t)
	real, link := t.TempDir(), filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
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
		{"one that is bound by a link", contract.ChangeWorkspace{AddFolder: real}, []string{"/one", "/agents", link, "/two"}},
		{"one less", contract.ChangeWorkspace{RemoveFolder: "/one"}, []string{"/agents", link, "/two"}},
		{"one that is not bound", contract.ChangeWorkspace{RemoveFolder: "/one"}, []string{"/agents", link, "/two"}},
		{"one by its other path", contract.ChangeWorkspace{RemoveFolder: real}, []string{"/agents", "/two"}},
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

// A workspace.json in the middle of an edit takes nothing away: the name and the
// folders it said last stay beside its problem. With none said yet they are not
// known, which is another thing than a Workspace that binds no folder.
func TestAWorkspaceInTheMiddleOfAnEditKeepsWhatItSaid(t *testing.T) {
	d := newDesk(t)
	info := d.create(t, "Taxes", "/one")
	for _, broken := range []string{`{"name": "Taxes", "folders": ["/one"]},`, `{"name": "Taxes", "folders": "/one"}`} {
		d.write(t, info.ID, "workspace.json", broken)
		w, err := d.Get(info.ID)
		if err != nil || w.Name != "Taxes" || len(w.Folders) != 1 || len(w.Problems) != 1 || w.Unknown != nil {
			t.Errorf("after %s: %+v, %v; want what the file said last and its problem", broken, w, err)
		}
		fresh := New(Config{GlobalDir: d.global, Home: d.home})
		if w, err = fresh.Get(info.ID); err != nil || !errors.Is(w.Unknown, ErrInvalid) || !strings.Contains(w.Unknown.Error(), "workspace.json") || len(w.Problems) != 1 {
			t.Errorf("a first reading of %s: %+v, %v; want a refusal that names the file", broken, w, err)
		}
	}
	d.write(t, info.ID, "workspace.json", `{"name": "Taxes"}`)
	if w, _ := d.Get(info.ID); len(w.Folders) != 0 || len(w.Problems) != 0 {
		t.Errorf("once mended: %+v", w)
	}
}

// Two Daemons that change one Workspace at once lose no change, and the text
// around it stays as the person wrote it.
func TestTwoStoresLoseNoChange(t *testing.T) {
	d := newDesk(t)
	info := d.create(t, "Taxes")
	peer := New(Config{GlobalDir: d.global, Home: d.home})
	for i := range 10 {
		d.write(t, info.ID, "workspace.json", `{"note": "a & b",  "name": "Old", "folders": []}`)
		name := fmt.Sprint("New ", i)
		var wg sync.WaitGroup
		for s, c := range map[*Store]contract.ChangeWorkspace{d.Store: {Name: &name}, peer: {AddFolder: "/one"}} {
			wg.Go(func() {
				if _, err := s.Change(info.ID, c); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		want := fmt.Sprintf(`{"note": "a & b",  "name": "New %d", "folders": ["/one"]}`, i)
		if got := d.file(t, info.ID, "workspace.json"); got != want {
			t.Fatalf("workspace.json = %s, want %s", got, want)
		}
	}
}

// A workspace.json that does not parse is never written over.
func TestChangeNeverWritesOverAFileThatDoesNotParse(t *testing.T) {
	d := newDesk(t)
	info := d.create(t, "Taxes")
	d.write(t, info.ID, "workspace.json", "{ the person's text")
	name := "New"
	if _, err := d.Change(info.ID, contract.ChangeWorkspace{Name: &name}); !errors.Is(err, ErrInvalid) {
		t.Errorf("Change: %v, want ErrInvalid", err)
	}
	if got := d.file(t, info.ID, "workspace.json"); got != "{ the person's text" {
		t.Errorf("workspace.json = %q", got)
	}
}

// Removing a Workspace renames its workspace.json and touches nothing else.
func TestRemoveRenamesTheFileAndNothingElse(t *testing.T) {
	d := newDesk(t)
	info := d.create(t, "Taxes", "/one")
	d.write(t, info.ID, "AGENTS.md", "rules")
	d.write(t, info.ID, ".gotato/skills/x/SKILL.md", "skill")
	before := d.file(t, info.ID, "workspace.json")
	if err := d.Remove(info.ID); err != nil {
		t.Fatal(err)
	}
	if got := d.file(t, info.ID, "workspace.removed.json"); got != before {
		t.Errorf("workspace.removed.json = %q, want the old file %q", got, before)
	}
	for _, name := range []string{"AGENTS.md", ".gotato/skills/x/SKILL.md"} {
		if d.file(t, info.ID, name) == "" {
			t.Errorf("%s was touched", name)
		}
	}
	if _, ok := d.Find(info.Dir); ok {
		t.Error("a removed Workspace is still found")
	}
	if got := d.List().Workspaces; len(got) != 0 {
		t.Errorf("listed %+v", got)
	}
	if err := d.Remove(info.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("a second remove: %v, want ErrNotFound", err)
	}
	if again := d.create(t, "Taxes"); again.ID != "Taxes-2" {
		t.Errorf("a new Workspace of the name took %q, want the number after the removed one's", again.ID)
	}
}

// A Daemon with no configuration directory has no Workspaces, and refuses to
// make one in plain words.
func TestNoConfigurationDirectoryMeansNoWorkspaces(t *testing.T) {
	s := New(Config{Home: t.TempDir()})
	if list := s.List(); len(list.Workspaces) != 0 || len(list.Problems) != 0 {
		t.Errorf("list = %+v", list)
	}
	_, err := s.Create(contract.NewWorkspace{Name: "Taxes"})
	if !errors.Is(err, ErrNoDir) || !strings.Contains(err.Error(), "no configuration directory") {
		t.Errorf("Create: %v", err)
	}
	if _, ok := s.Find("/anything"); ok {
		t.Error("Find found a Workspace")
	}
}
