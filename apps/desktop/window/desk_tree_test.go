package window

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/internal/testkit"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// treeOf writes files under a new folder and returns it.
func treeOf(t *testing.T, files ...string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "work")
	for _, name := range append(files, ".git/HEAD") {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("text of "+name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// treeRig is a tree whose reads are applied by the test alone.
type treeRig struct {
	*folderTree

	t     *testing.T
	posts chan func()
}

func newTreeRig(t *testing.T, roots ...string) *treeRig {
	t.Helper()
	r := &treeRig{t: t, posts: make(chan func(), 64)}
	r.folderTree = newFolderTree(t.Context(), func(f func()) { r.posts <- f }, roots, ui.NewSignalFunc(map[string]bool{}, nil))
	return r
}

// reads applies the reads of n folders.
func (r *treeRig) reads(n int) {
	r.t.Helper()
	for range n {
		testkit.Receive(r.t, "a folder is read", r.posts)()
	}
}

// drawn writes the rows, two spaces for each folder over one.
func (r *treeRig) drawn(changed ...timeline.FileChange) []string {
	var out []string
	for _, row := range r.rows(changed) {
		line := strings.Repeat("  ", row.depth) + row.name + row.words
		if row.folder {
			line += "/"
		}
		if row.gone {
			line += " (deleted)"
		}
		out = append(out, line)
	}
	return out
}

func (r *treeRig) want(when string, got []string, want ...string) {
	r.t.Helper()
	if !slices.Equal(got, want) {
		r.t.Errorf("%s the tree is\n%s\nwant\n%s", when, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A folder is read as it opens, and shows its folders before its files. What Git
// keeps for itself does not show.
func TestTheTreeOpensFolderByFolder(t *testing.T) {
	root := treeOf(t, "b.go", "A.go", "window/chat.go", "window/kit/look.go", "docs/README.md")
	r := newTreeRig(t, root)
	r.reads(1)
	r.want("at first", r.drawn(), "work/", "  docs/", "  window/", "  A.go", "  b.go")
	r.toggle(filepath.Join(root, "window"))
	r.reads(1)
	r.want("with a folder open", r.drawn(), "work/", "  docs/", "  window/", "    kit/", "    chat.go", "  A.go", "  b.go")
	r.toggle(filepath.Join(root, "window"))
	r.want("with it closed again", r.drawn(), "work/", "  docs/", "  window/", "  A.go", "  b.go")
}

// A file is shown in its place, with every folder over it open, and a file outside
// the folders of the conversation is in no tree.
func TestTheTreeRevealsAFile(t *testing.T) {
	root := treeOf(t, "a.go", "window/kit/look.go")
	r := newTreeRig(t, root)
	r.reads(1)
	if !r.reveal(filepath.Join(root, "window/kit/look.go")) {
		t.Fatal("the tree does not hold its own file")
	}
	r.reads(2)
	r.want("with a file revealed", r.drawn(), "work/", "  window/", "    kit/", "      look.go", "  a.go")
	for _, path := range []string{root, filepath.Dir(root), filepath.Join(root, "../other/a.go"), "a.go"} {
		if r.reveal(path) {
			t.Errorf("%s is in the tree", path)
		}
	}
}

// A file the conversation deleted stands where it was, and one that came back is
// there once.
func TestTheTreeKeepsDeletedFiles(t *testing.T) {
	root := treeOf(t, "a.go", "c.go")
	r := newTreeRig(t, root)
	r.reads(1)
	gone := func(name string) timeline.FileChange {
		return timeline.FileChange{Path: filepath.Join(root, name), Deleted: true}
	}
	r.want("after two deletions", r.drawn(gone("b.go"), gone("c.go")), "work/", "  a.go", "  b.go (deleted)", "  c.go")
}

// The tree follows the disk as the conversation changes files.
func TestTheTreeIsReadAgain(t *testing.T) {
	root := treeOf(t, "a.go")
	r := newTreeRig(t, root)
	r.reads(1)
	if err := os.WriteFile(filepath.Join(root, "new.go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r.refresh()
	r.reads(1)
	r.want("after a file came", r.drawn(), "work/", "  a.go", "  new.go")
}

// A folder that is empty, very large or not there says so in one row.
func TestTheTreeSaysWhatItDoesNotShow(t *testing.T) {
	root := treeOf(t)
	r := newTreeRig(t, root, filepath.Join(root, "missing"))
	r.reads(2)
	r.want("of an empty and a missing folder", r.drawn(), "work/", "  Empty", "missing/", "  Could not open it: it was moved or deleted.")
	large := fstest.MapFS{}
	for i := range treeMost + 3 {
		large[fmt.Sprintf("%05d", i)] = &fstest.MapFile{}
	}
	dir, err := large.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	if got := folderHolding("/large", dir); len(got.entries) != treeMost || got.words(treeMost) != "3 more" {
		t.Errorf("%d entries of a large folder show, and it says %q", len(got.entries), got.words(treeMost))
	}
}
