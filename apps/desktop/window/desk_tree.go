package window

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// treeMost is the most entries of one folder the tree names.
const treeMost = 2000

// treeHidden are the names the tree leaves out: what Git and Finder keep for
// themselves.
var treeHidden = []string{".git", ".DS_Store"}

// treeEntry is a file or a folder of the tree.
type treeEntry struct {
	name   string
	folder bool
}

// treeFolder is what was read of a folder: its entries, folders first, how many
// more it has, and why it could not be read.
type treeFolder struct {
	entries []treeEntry
	more    int
	problem error
}

// treeRow is one row of the tree as it shows: an entry, or words about the folder
// over it. gone says that the file was deleted.
type treeRow struct {
	path, name string
	depth      int
	folder     bool
	open       bool
	gone       bool
	words      string
}

// folderTree is the folders a conversation works in, as the page of the files
// lists them. A folder is read as it opens, and again as the conversation changes
// files.
type folderTree struct {
	ctx  context.Context
	post func(func())
	// roots are the folders at the top.
	roots []string
	open  *ui.Signal[map[string]bool]
	read  *ui.Signal[map[string]treeFolder]
}

// newFolderTree returns the tree of some folders, which reads until ctx ends. open
// are the folders that stood open when the person last saw it, or none.
func newFolderTree(ctx context.Context, post func(func()), roots []string, open *ui.Signal[map[string]bool]) *folderTree {
	t := &folderTree{ctx: ctx, post: post, roots: roots, open: open, read: ui.NewSignalFunc(map[string]treeFolder{}, nil)}
	if len(open.Peek()) > 0 {
		t.refresh()
		return t
	}
	for _, root := range roots {
		t.unfold(root)
	}
	return t
}

// treeRoots are the folders the tree of a conversation starts with: the one it
// works in, or those bound to its named Workspace. The home folder is a place to
// start from and no work, so a conversation in it has no tree.
func (a *App) treeRoots(cv *conversation) []string {
	root := a.workspaceOf(cv)
	w, named := a.spaces.places().byDir(root)
	switch {
	case root == "" || root == a.cfg.Home:
		return nil
	case !named:
		return []string{root}
	}
	var out []string
	for _, f := range w.Folders {
		out = append(out, cmp.Or(f.Dir, a.spaces.expand(f.Path)))
	}
	return out
}

// toggle opens or closes a folder.
func (t *folderTree) toggle(path string) {
	if !t.open.Peek()[path] {
		t.unfold(path)
		return
	}
	open := maps.Clone(t.open.Peek())
	delete(open, path)
	t.open.Set(open)
}

// unfold opens a folder and reads it.
func (t *folderTree) unfold(path string) {
	open := maps.Clone(t.open.Peek())
	open[path] = true
	t.open.Set(open)
	t.load(path)
}

// reveal opens the folders over a file, and reports whether the tree holds it.
func (t *folderTree) reveal(path string) bool {
	root := t.rootOf(path)
	if root == "" {
		return false
	}
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		if !t.open.Peek()[dir] {
			t.unfold(dir)
		}
		if dir == root {
			return true
		}
	}
}

// rootOf is the folder at the top that holds a path, or "".
func (t *folderTree) rootOf(path string) string {
	for _, root := range t.roots {
		if rel, err := filepath.Rel(root, path); err == nil && rel != "." && filepath.IsLocal(rel) {
			return root
		}
	}
	return ""
}

// refresh reads the open folders again.
func (t *folderTree) refresh() {
	for path := range t.open.Peek() {
		t.load(path)
	}
}

// load reads a folder and shows what it holds.
func (t *folderTree) load(path string) {
	go func() {
		// [LIVENESS] a disk that sleeps or is far away answers when it can, which the window does not wait for.
		got := readFolder(path)
		t.post(func() {
			if t.ctx.Err() != nil {
				return
			}
			read := maps.Clone(t.read.Peek())
			read[path] = got
			t.read.Set(read)
		})
	}()
}

// readFolder reads the entries of a folder. A link to a folder is one too.
func readFolder(path string) treeFolder {
	dir, err := os.ReadDir(path)
	if err != nil {
		return treeFolder{problem: problemOfFile(err)}
	}
	return folderHolding(path, dir)
}

// folderHolding is the folder at path with what the disk says it holds.
func folderHolding(path string, dir []fs.DirEntry) treeFolder {
	var out treeFolder
	for _, entry := range dir {
		if slices.Contains(treeHidden, entry.Name()) {
			continue
		}
		// [LIVENESS] a folder can hold more files than anyone reads, and each takes a row.
		if len(out.entries) == treeMost {
			out.more++
			continue
		}
		folder := entry.IsDir()
		if entry.Type()&fs.ModeSymlink != 0 {
			info, err := os.Stat(filepath.Join(path, entry.Name()))
			folder = err == nil && info.IsDir()
		}
		out.entries = append(out.entries, treeEntry{entry.Name(), folder})
	}
	slices.SortStableFunc(out.entries, byNameFoldersFirst)
	return out
}

func byNameFoldersFirst(a, b treeEntry) int {
	if a.folder != b.folder {
		if a.folder {
			return -1
		}
		return 1
	}
	return cmp.Or(strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name)), strings.Compare(a.name, b.name))
}

// only is the folder at the top where there is one, which the heading of the tree names
// in place of a row, or "".
func (t *folderTree) only() string {
	if len(t.roots) == 1 {
		return t.roots[0]
	}
	return ""
}

// rows are the rows of the tree as its folders stand open, with the files that the
// conversation deleted where they were. A binding that calls it follows the folders.
func (t *folderTree) rows(changed []timeline.FileChange) []treeRow {
	gone := map[string][]treeEntry{}
	for _, f := range changed {
		if f.Deleted {
			gone[filepath.Dir(f.Path)] = append(gone[filepath.Dir(f.Path)], treeEntry{name: filepath.Base(f.Path)})
		}
	}
	w := treeWalk{open: t.open.Get(), read: t.read.Get(), gone: gone}
	if root := t.only(); root != "" {
		w.holds(treeRow{path: root, depth: -1})
		return w.out
	}
	for _, root := range t.roots {
		w.folder(treeRow{path: root, name: filepath.Base(root), folder: true})
	}
	return w.out
}

// treeWalk lays the open folders of a tree out in rows.
type treeWalk struct {
	open map[string]bool
	read map[string]treeFolder
	gone map[string][]treeEntry
	out  []treeRow
}

// folder adds a folder, and what it holds while it is open.
func (w *treeWalk) folder(at treeRow) {
	at.open = w.open[at.path]
	w.out = append(w.out, at)
	if at.open {
		w.holds(at)
	}
}

// holds adds what a folder holds.
func (w *treeWalk) holds(at treeRow) {
	held, known := w.read[at.path]
	if !known {
		return
	}
	entries := slices.Clone(held.entries)
	deleted := map[string]bool{}
	for _, entry := range w.gone[at.path] {
		// A file that came back after it was deleted is there.
		if !slices.Contains(held.entries, entry) {
			entries, deleted[entry.name] = append(entries, entry), true
		}
	}
	slices.SortStableFunc(entries, byNameFoldersFirst)
	for _, entry := range entries {
		row := treeRow{path: filepath.Join(at.path, entry.name), name: entry.name, depth: at.depth + 1, folder: entry.folder}
		if entry.folder {
			w.folder(row)
			continue
		}
		row.gone = deleted[entry.name]
		w.out = append(w.out, row)
	}
	if words := held.words(len(entries)); words != "" {
		w.out = append(w.out, treeRow{path: at.path, depth: at.depth + 1, words: words})
	}
}

// words says what the tree does not show of a folder, which holds shown entries.
func (f treeFolder) words(shown int) string {
	own, _ := errors.AsType[fileProblem](f.problem)
	switch {
	case f.problem != nil:
		return withReason("Could not open it", string(own))
	case f.more > 0:
		return grouped(f.more) + " more"
	case shown == 0:
		return "Empty"
	}
	return ""
}
