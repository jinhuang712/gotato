package local

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/harness/workspaces"
)

// linkTo makes a link to dir with another name.
func linkTo(t *testing.T, dir string) string {
	t.Helper()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	return link
}

// A folder that is opened through a link is the folder itself, so all that
// compares folders, or walks one, sees one folder.
func TestALinkedFolderIsTheFolderItself(t *testing.T) {
	t.Parallel()
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := localWorkspace(linkTo(t, real)); err != nil || got != real {
		t.Errorf("localWorkspace of a link = %q, %v, want %q", got, err, real)
	}
}

// The Workspaces of a configuration directory that is reached through a link are
// where a Session in them works, so the two are found by one path.
func TestTheWorkspacesOfALinkedConfigurationAreFoundByTheirPath(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "workspaces", "taxes")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "workspace.json"), []byte(`{"name":"Taxes"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	found, problems := workspaces.New(workspaces.Config{GlobalDir: linkTo(t, dir)}).Scan()
	if len(found) != 1 || len(problems) != 0 {
		t.Fatalf("Scan = %+v, %v", found, problems)
	}
	if got, err := localWorkspace(found[0].Dir); err != nil || got != found[0].Dir {
		t.Errorf("a Session in %q works in %q, %v", found[0].Dir, got, err)
	}
}

// A Session stored with the path of a link still lists the instructions of the
// folders below it, under the path it has.
func TestAStoredLinkListsItsFolders(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "AGENTS.md"), []byte("Sub.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	snap, err := registry.New(registry.Config{}).Current(linkTo(t, dir))
	if err != nil || len(snap.Folders) != 1 || snap.Folders[0] != "sub/AGENTS.md" {
		t.Errorf("Folders = %q, %v", snap.Folders, err)
	}
}
