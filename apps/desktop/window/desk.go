package window

import (
	"cmp"
	"context"
	"maps"
	"path/filepath"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/syntax"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// This file is what the page of the files knows: which file is open, how the person
// looks at it, and what changed in it. What it looks like is in desk_view.go.

// The ways to look at a file.
const (
	wayCode = iota
	wayInline
	wayPair
)

// deskLook is how the person looks at files, which stays as long as the window is
// open.
type deskLook struct {
	// way is how a file that changed shows, all whether every changed file shows in
	// one list (1) or the one picked (0), and margin whether comments stand beside the
	// code (1) or under their line (0).
	way, all, margin *ui.Signal[int]
	// listed says that the files show beside the open one, where there is room.
	listed *ui.Signal[bool]
	// open are the folders of the tree that stand open, and words what the person wrote
	// on lines and did not add yet, by the id of a conversation.
	open  map[string]*ui.Signal[map[string]bool]
	words map[string]map[lineSpot]*ui.Signal[string]
}

func newDeskLook() deskLook {
	return deskLook{way: ui.NewSignal(wayInline), all: ui.NewSignal(0), margin: ui.NewSignal(0), listed: ui.NewSignal(true), open: map[string]*ui.Signal[map[string]bool]{}, words: map[string]map[lineSpot]*ui.Signal[string]{}}
}

// folds are the open folders of the tree of a conversation.
func (l *deskLook) folds(id string) *ui.Signal[map[string]bool] {
	if l.open[id] == nil {
		l.open[id] = ui.NewSignalFunc(map[string]bool{}, nil)
	}
	return l.open[id]
}

// unadded are the comments that a person left half written in a conversation.
func (l *deskLook) unadded(id string) map[lineSpot]*ui.Signal[string] {
	if l.words[id] == nil {
		l.words[id] = map[lineSpot]*ui.Signal[string]{}
	}
	return l.words[id]
}

// deskWant is the comparison the page needs of a file: what the conversation did to
// it, or the file on disk against HEAD.
type deskWant struct {
	path  string
	head  bool
	edits []timeline.FileEdit
}

func (w deskWant) equal(v deskWant) bool {
	return w.path == v.path && w.head == v.head && slices.Equal(w.edits, v.edits)
}

// compareTimeout is how long a comparison may take.
const compareTimeout = 5 * time.Second

// fileDesk is the page of the files: the files of the conversation and the tree of
// its folders, beside the one that is open.
type fileDesk struct {
	a    *App
	c    *ui.Context
	cv   *conversation
	ctx  context.Context
	look *deskLook
	tree *folderTree
	// path is the open file, "" for none, and seek the line it was asked for.
	path *ui.Signal[string]
	seek lineSpot
	// atCode shows the code of the open file, however the person looks at files, for
	// one that was asked for at a line. source shows a page of Markdown as it is written,
	// and not laid out.
	atCode, source *ui.Signal[bool]
	// file is the file that shows as it is on disk, nil while its changes do.
	file *ui.Signal[*fileView]
	// list is what shows of the changes.
	list *codeList
	// head compares with HEAD in place of what the conversation did.
	head *ui.Signal[bool]
	// asked is what was asked for of each file, and texts what came of it.
	asked map[string]deskWant
	texts *ui.Signal[map[string]deskText]
	// unfolded are the lines between the changes that the person asked for, by the path
	// of a file and by their numbers before the changes, which stay as the Agent goes on.
	unfolded *ui.Signal[map[string][]lineRange]
	notes    *deskNotes
	// find is the find field of the open file.
	find *pageFind
	// places are where each file is scrolled, by how it shows.
	places map[deskShown]*ui.ScrollState
	// size is the size of the page under its header, and picking says that the files
	// stand in the place of the open one, which has no room beside them.
	size    ui.Reader[ui.Size]
	picking *ui.Signal[bool]
}

// deskShown is what stands beside the files.
type deskShown struct {
	path     string
	way      int
	all      bool
	head     bool
	wraps    bool
	revision int
}

// newFileDesk opens the page at a file of the conversation, or without one at the
// first that changed with a recorded edit, or else the first it read.
func (a *App) newFileDesk(cv *conversation, target inspectionTarget) *fileDesk {
	ctx, cancel := context.WithCancel(a.daemon.ctx)
	ui.OnCleanup(cancel)
	known := a.files.changes.Peek()
	d := &fileDesk{
		a: a, c: ui.Current(), cv: cv, ctx: ctx, look: &a.files.look, seek: target.spot,
		atCode: ui.NewSignal(target.code), source: ui.NewSignal(target.spot.no > 0), file: ui.NewSignal[*fileView](nil),
		path: ui.NewSignal(cmp.Or(target.item, deskStart(cv.live.Peek(), known))), head: ui.NewSignal(false),
		asked: map[string]deskWant{}, texts: ui.NewSignalFunc(map[string]deskText{}, nil), unfolded: ui.NewSignalFunc(map[string][]lineRange{}, nil),
		places: map[deskShown]*ui.ScrollState{}, picking: ui.NewSignal(false),
	}
	d.find = a.newPageFind(d.hasText)
	d.notes = newDeskNotes(a.draft, d.look.unadded(cv.id), func() bool { return d.look.margin.Get() == 1 && d.marginFits() })
	d.tree = newFolderTree(ctx, a.daemon.post, ui.Untrack(func() []string { return a.treeRoots(cv) }), d.look.folds(cv.id))
	return d
}

// deskStart is the file the page opens with.
func deskStart(state *timeline.State, known changes) string {
	for _, f := range known.files {
		if f.Added+f.Removed > 0 && slices.ContainsFunc(state.FileEdits(f.Path), func(e timeline.FileEdit) bool { return e.Kind != timeline.FileEditUnknown }) {
			return f.Path
		}
	}
	if len(known.files) > 0 {
		return known.files[0].Path
	}
	if len(known.reads) > 0 {
		return known.reads[0].detail
	}
	return ""
}

// follow reads what the page needs as the person looks at another file and as the
// conversation changes one.
func (d *fileDesk) follow() {
	ui.Watch(d.path.Get, func(path, _ string) {
		if path != "" {
			d.tree.reveal(path)
		}
	})
	ui.WatchFunc(func() changes { return d.a.files.changes.Get() }, func(known, _ changes) {
		if d.path.Peek() == "" {
			d.path.Set(deskStart(d.cv.live.Peek(), known))
		}
		d.tree.refresh()
	}, nil)
	ui.WatchFunc(d.wants, func(wants, _ []deskWant) {
		for _, w := range wants {
			if have, asked := d.asked[w.path]; !asked || !have.equal(w) {
				d.asked[w.path] = w
				d.compare(w)
			}
		}
	}, func(x, y []deskWant) bool { return slices.EqualFunc(x, y, deskWant.equal) })
}

// wants are the comparisons that what shows needs.
func (d *fileDesk) wants() []deskWant {
	head := d.head.Get()
	state := messagesAt(d.cv.state()).state
	var out []deskWant
	for _, path := range d.shownPaths() {
		if head || d.changed(path) {
			w := deskWant{path: path, head: head}
			if !head {
				w.edits = state.FileEdits(path)
			}
			out = append(out, w)
		}
	}
	return out
}

// shownPaths are the files that show: the open one, or every changed one.
func (d *fileDesk) shownPaths() []string {
	if d.allShown() {
		var out []string
		for _, f := range d.a.files.changes.Get().files {
			out = append(out, f.Path)
		}
		return out
	}
	if path := d.path.Get(); path != "" {
		return []string{path}
	}
	return nil
}

// change is what the conversation did to a file, and false for one it did not
// change. A binding that calls it follows the changes.
func (d *fileDesk) change(path string) (timeline.FileChange, bool) {
	files := d.a.files.changes.Get().files
	i := slices.IndexFunc(files, func(f timeline.FileChange) bool { return f.Path == path })
	if i < 0 {
		return timeline.FileChange{}, false
	}
	return files[i], true
}

func (d *fileDesk) changed(path string) bool { _, ok := d.change(path); return ok }

// written reports whether the open file is a text, which has lines to compare and to
// comment on.
func (d *fileDesk) written() bool {
	switch kindOfPath(d.path.Get()) {
	case filePicture, filePDF, fileOutside:
		return false
	default:
		return true
	}
}

// compares reports whether the open file has a comparison to show.
func (d *fileDesk) compares() bool {
	return d.written() && (d.head.Get() || d.changed(d.path.Get()))
}

// way is how the open file shows: as the person chose, but a file that did not
// change, or that was asked for at a line, as its code, and two columns only where
// there is room for them.
func (d *fileDesk) way() int {
	switch way := d.look.way.Get(); {
	case d.atCode.Get(), !d.compares():
		return wayCode
	case way == wayPair && !d.pairFits():
		return wayInline
	default:
		return way
	}
}

// chooseWay takes the way the person picked, which holds for the next files too.
func (d *fileDesk) chooseWay(way int) {
	d.atCode.Set(false)
	d.source.Set(true)
	d.look.way.Set(way)
}

// laidOut reports whether the open file is a page of Markdown that shows as it reads.
func (d *fileDesk) laidOut() bool { return d.way() == wayCode && d.marked() && !d.source.Get() }

// marked reports whether the open file is a page of Markdown.
func (d *fileDesk) marked() bool { return kindOfPath(d.path.Get()) == fileMarkdown }

// allShown reports whether every changed file shows in one list.
func (d *fileDesk) allShown() bool { return d.way() != wayCode && d.look.all.Get() == 1 }

// shown is what stands beside the files. A binding that calls it follows the choices.
func (d *fileDesk) shown() deskShown {
	out := deskShown{way: d.way(), wraps: d.a.prefs.Get().WrapCode || d.notes.margin()}
	switch {
	case out.way == wayCode:
		out.path = d.path.Get()
		out.revision = len(messagesAt(d.cv.state()).state.FileEdits(out.path))
	case d.allShown():
		out.all, out.head = true, d.head.Get()
	default:
		out.path, out.head = d.path.Get(), d.head.Get()
	}
	return out
}

// placeOf is where what shows is scrolled. A file that changed meanwhile stays where
// it was.
func (d *fileDesk) placeOf(shown deskShown) *ui.ScrollState {
	shown.revision, shown.wraps = 0, false
	if d.places[shown] == nil {
		d.places[shown] = ui.NewScrollState()
	}
	return d.places[shown]
}

// pick opens a file, and where every changed file shows it goes to that one.
func (d *fileDesk) pick(path string) {
	d.seek = lineSpot{}
	d.atCode.Set(false)
	d.source.Set(false)
	d.picking.Set(false)
	d.path.Set(path)
	if d.list != nil {
		d.list.toFile(path)
	}
}

// root is the folder that a file is compared in: that of the conversation, or the one
// bound to its named Workspace that holds the file.
func (d *fileDesk) root(path string) string {
	return ui.Untrack(func() string {
		root := d.a.workspaceOf(d.cv)
		if w, ok := d.a.spaces.places().byDir(root); ok {
			root, _ = d.a.spaces.folderIn(w, filepath.Dir(path))
		}
		return root
	})
}

// compare works out a comparison away from the UI thread, and shows it unless the
// page asked for another one of the file since.
func (d *fileDesk) compare(w deskWant) {
	root := d.root(w.path)
	go func() {
		ctx, cancel := context.WithTimeout(d.ctx, compareTimeout)
		defer cancel()
		got := w.compared(ctx, root)
		d.a.daemon.post(func() {
			// [CONTRACT] a page that closed, or that looks at something else by now, takes no late answer.
			if d.ctx.Err() != nil || !d.asked[w.path].equal(w) {
				return
			}
			next := maps.Clone(d.texts.Peek())
			next[w.path] = got
			d.texts.Set(next)
		})
	}()
}

// compared is the comparison, which it reads from disk.
func (w deskWant) compared(ctx context.Context, root string) deskText {
	lang := syntax.LanguageFor(w.path)
	if w.head {
		before, after, err := gitVersions(ctx, root, w.path)
		if err != nil {
			return deskText{rows: noDiff(err)}
		}
		return versionDiff(before, after, lang)
	}
	data, size, err := readStart(w.path, diffMaxBytes)
	if err != nil || size > diffMaxBytes || !utf8.Valid(data) {
		return deskText{rows: sessionDiff(w.edits)}
	}
	return sessionText(w.edits, string(data), lang)
}

// comparison are the rows of what shows of the changes.
func (d *fileDesk) comparison(shown deskShown) []deskRow {
	texts, waits := d.texts.Get(), waitLinesAlone
	if shown.all {
		waits = waitLinesAmong
	}
	var out []deskRow
	for i, path := range d.shownPaths() {
		if shown.all {
			out = append(out, deskRow{kind: deskFile, path: path, n: i})
		}
		text, known := texts[path]
		switch {
		case !known:
			out = append(out, waitRows(path, waits)...)
		case shown.way == wayPair:
			out = append(out, pairRows(path, text.unfolded(d.shownLines(path)))...)
		default:
			out = append(out, inlineRows(path, text.unfolded(d.shownLines(path)))...)
		}
	}
	return out
}
