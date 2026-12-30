package sandbox

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// changedOf decodes the files a command's result says it changed.
func changedOf(t *testing.T, meta map[string]string) []contract.ChangedFile {
	t.Helper()
	raw, ok := meta[contract.MetaChanged]
	if !ok {
		return nil
	}
	var files []contract.ChangedFile
	if err := json.Unmarshal([]byte(raw), &files); err != nil {
		t.Fatalf("%s = %q: %v", contract.MetaChanged, raw, err)
	}
	return files
}

// A command's result names each file of the Workspace it created, changed or
// deleted, in the order of their paths, and leaves out the folder of Git and
// the files it did not touch.
func TestBashNamesTheFilesItChanged(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	for _, name := range []string{"keep.txt", "old.txt", "grow.txt", ".git/HEAD"} {
		writeFile(t, filepath.Join(ws, name), "x\n")
	}
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "echo new > new.txt; rm old.txt; echo more >> grow.txt; echo y > .git/HEAD"})
	want := []contract.ChangedFile{
		{Path: filepath.Join(ws, "grow.txt")},
		{Path: filepath.Join(ws, "new.txt"), Created: true},
		{Path: filepath.Join(ws, "old.txt"), Deleted: true},
	}
	if got := changedOf(t, r.Metadata); !slices.Equal(got, want) {
		t.Fatalf("changed = %+v, want %+v", got, want)
	}
	if _, ok := r.Metadata[contract.MetaChangedMore]; ok {
		t.Errorf("metadata = %v, want no count of more", r.Metadata)
	}
	r = call(t, s, contract.ToolBash, contract.BashArgs{Command: "cat keep.txt"})
	if _, ok := r.Metadata[contract.MetaChanged]; ok {
		t.Errorf("a command that changed nothing named %q", r.Metadata[contract.MetaChanged])
	}
}

// Past changedListMax files a result lists the first and counts the rest.
func TestBashCountsTheChangesPastTheList(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "i=0; while [ $i -lt 105 ]; do : > f$i; i=$((i+1)); done"})
	if got := changedOf(t, r.Metadata); len(got) != changedListMax {
		t.Fatalf("listed %d files, want %d", len(got), changedListMax)
	}
	if more := r.Metadata[contract.MetaChangedMore]; more != "5" {
		t.Errorf("%s = %q, want 5", contract.MetaChangedMore, more)
	}
}

// A Workspace past the limit is not walked to its end, and its changes are
// not named.
func TestBashTracksNoWorkspacePastTheLimit(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	localShellOf(t, s).track.limit = 2
	for _, name := range []string{"a", "b", "c"} {
		writeFile(t, filepath.Join(ws, name), "x")
	}
	r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "rm a"})
	if _, ok := r.Metadata[contract.MetaChanged]; ok {
		t.Errorf("a Workspace past the limit named %q", r.Metadata[contract.MetaChanged])
	}
	if r.Metadata[contract.MetaExitCode] != "0" {
		t.Errorf("metadata = %v", r.Metadata)
	}
}

// bound is a Sandbox whose workspace binds folders, which the test may change
// between commands.
type bound struct {
	*Sandbox

	ws      string
	folders []string
}

func newBound(t *testing.T, folders ...string) *bound {
	t.Helper()
	b := &bound{ws: realDir(t), folders: folders}
	s, err := New(Config{
		Workspace:  func(models.SessionID) (string, error) { return b.ws, nil },
		ScratchDir: filepath.Join(realDir(t), "scratch"),
		Folders:    func(string) []string { return b.folders },
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	b.Sandbox = s
	return b
}

// changed runs a command and returns the paths it names, in order.
func (b *bound) changed(t *testing.T, command string) []string {
	t.Helper()
	r := call(t, b.Sandbox, contract.ToolBash, contract.BashArgs{Command: command})
	var paths []string
	for _, f := range changedOf(t, r.Metadata) {
		paths = append(paths, f.Path)
	}
	return paths
}

// A command in a Workspace of two folders names the files it changed in the
// Workspace's directory and in each folder, in the order of their paths; a
// folder bound after one command counts at the next.
func TestBashNamesTheFilesItChangedInTheBoundFolders(t *testing.T) {
	t.Parallel()
	one, two := realDir(t), realDir(t)
	b := newBound(t, one)
	got := b.changed(t, "echo a > '"+b.ws+"/own'; echo b > '"+one+"/new'; echo c > '"+two+"/untracked'")
	want := []string{filepath.Join(b.ws, "own"), filepath.Join(one, "new")}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("changed = %v, want %v", got, want)
	}
	b.folders = []string{one, two}
	got = b.changed(t, "echo d > '"+two+"/next'; rm '"+one+"/new'")
	want = []string{filepath.Join(one, "new"), filepath.Join(two, "next")}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("after binding the second folder changed = %v, want %v", got, want)
	}
}

// A folder inside the Workspace's directory or inside another bound folder,
// and a folder named twice, are walked once, so a file is named once.
func TestBashWalksAFolderOnce(t *testing.T) {
	t.Parallel()
	outer := realDir(t)
	inner := filepath.Join(outer, "inner")
	writeFile(t, filepath.Join(inner, "keep"), "x")
	b := newBound(t, inner, outer, outer)
	watched := distinctFolders(b.work.folders(b.ws))
	if len(watched) != 2 || watched[0] != b.ws || watched[1] != outer {
		t.Errorf("folders = %v, want the Workspace and the outer folder", watched)
	}
	if got := b.changed(t, "echo y > '"+inner+"/keep'"); !slices.Equal(got, []string{filepath.Join(inner, "keep")}) {
		t.Errorf("changed = %v, want the file once", got)
	}
}

// Each folder has a limit of its own: one past it is not tracked, and the
// others still are.
func TestBashLimitsEachFolderOnItsOwn(t *testing.T) {
	t.Parallel()
	huge, small := realDir(t), realDir(t)
	for _, name := range []string{"a", "b", "c"} {
		writeFile(t, filepath.Join(huge, name), "x")
	}
	b := newBound(t, huge, small)
	localShellOf(t, b.Sandbox).track.limit = 2
	got := b.changed(t, "rm '"+huge+"/a'; echo y > '"+small+"/new'; echo z > '"+b.ws+"/own'")
	want := []string{filepath.Join(b.ws, "own"), filepath.Join(small, "new")}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("changed = %v, want %v, with nothing of the huge folder", got, want)
	}
}

// Generated Python bytecode/cache directories and mtime-only no-op rewrites
// are excluded from changed files, while true same-length edits are reported.
func TestBashIgnoresPythonCacheAndNoOpEdits(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeFile(t, filepath.Join(ws, "keep.txt"), "unchanged\n")
	writeFile(t, filepath.Join(ws, "same.txt"), "bar\n")
	r := call(t, s, contract.ToolBash, contract.BashArgs{
		Command: "mkdir -p __pycache__ .pytest_cache/v && echo x > __pycache__/app.cpython-312.pyc && " +
			"echo y > .pytest_cache/v/state && echo z > extra.pyc && sleep 0.02 && " +
			"cp keep.txt keep.tmp && mv keep.tmp keep.txt && printf 'baz\\n' > same.txt",
	})
	want := []contract.ChangedFile{{Path: filepath.Join(ws, "same.txt")}}
	if got := changedOf(t, r.Metadata); !slices.Equal(got, want) {
		t.Fatalf("changed = %+v, want only %+v", got, want)
	}
}

// A folder reached through a link is walked like any other, and its files are
// named by where they are. One bound by its own path as well counts once.
func TestBashNamesTheFilesOfAFolderBehindALink(t *testing.T) {
	t.Parallel()
	kept := realDir(t)
	b := newBound(t, kept)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(kept, link); err != nil {
		t.Fatal(err)
	}
	b.ws = link
	if got, want := b.changed(t, "echo x > new"), []string{filepath.Join(kept, "new")}; !slices.Equal(got, want) {
		t.Errorf("changed = %v, want %v", got, want)
	}
}
