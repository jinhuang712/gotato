package sandbox

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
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
	s, ws := newTestSandbox(t)
	s.trackLimit = 2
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
