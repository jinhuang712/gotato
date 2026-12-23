package window

import (
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// fileItemKind is what a row of the files is.
type fileItemKind int

const (
	// fileChanged is a file that changed, and fileMore how many more changed than
	// are named.
	fileChanged fileItemKind = iota
	fileMore
	// fileRead is a file that was only read.
	fileRead
)

// fileItem is one row of the files, which holds the one value of its kind.
type fileItem struct {
	kind   fileItemKind
	change timeline.FileChange
	more   int
	read   usedItem
}

// key names a row among the files.
func (it fileItem) key() string {
	switch it.kind {
	case fileMore:
		return "more"
	case fileChanged:
		return it.change.Path
	default:
		return it.read.key()
	}
}

// changedRows are the rows of the changed files, with those not named last.
func (c changes) changedRows() []fileItem {
	var out []fileItem
	for _, f := range c.files {
		out = append(out, fileItem{kind: fileChanged, change: f})
	}
	if c.sum.more > 0 {
		out = append(out, fileItem{kind: fileMore, more: c.sum.more})
	}
	return out
}

// readRows are the rows of the files that were only read.
func (c changes) readRows() []fileItem {
	out := make([]fileItem, len(c.reads))
	for i, it := range c.reads {
		out[i] = fileItem{kind: fileRead, read: it}
	}
	return out
}

// rows are the changed files and then those only read.
func (c changes) rows() []fileItem { return append(c.changedRows(), c.readRows()...) }

// groups are the rows of the files as the page lists them.
func (c changes) groups() []rowGroup[fileItem] {
	return []rowGroup[fileItem]{{"Changed", c.sum.changed(), c.changedRows()}, {"Read", len(c.reads), c.readRows()}}
}

// filesList builds the files of the large card, a few of them in view.
func (v *filesView) filesList(columns func() int) {
	rows := func() []fileItem { return v.changes.Get().rows() }
	rowList(rows, fitted(columns, func() int { return len(rows()) }), listShown, func(it fileItem) {
		v.fileRowCell(it, func(f timeline.FileChange) { v.fileCell(f, nil) }, func(it usedItem) { v.a.cards.usedCell(cardFiles, it) })
	})
}

// filesPage builds the files of the page in groups, with change and read the
// cells of a file that changed and of one that was only read.
func (v *filesView) filesPage(change func(timeline.FileChange), read func(usedItem)) {
	groupList(&v.a.kit, func() []rowGroup[fileItem] { return v.changes.Get().groups() }, fileItem.key, func(it fileItem) { v.fileRowCell(it, change, read) })
}

// fileRowCell builds one row of the files with the cell of its kind.
func (v *filesView) fileRowCell(it fileItem, change func(timeline.FileChange), read func(usedItem)) {
	switch it.kind {
	case fileMore:
		v.a.label(grouped(it.more)+" more").Style(s.Padding(0, listPad), s.Grow(1), s.Basis(0))
	case fileChanged:
		change(it.change)
	default:
		read(it.read)
	}
}

// fitted limits columns to the number of rows there are, so that a list with
// fewer rows than columns leaves no column empty: a lone row then takes the
// whole width, and the figures at its end stand in line with those of the
// card's title.
func fitted(columns, rows func() int) func() int {
	return func() int { return max(1, min(columns(), rows())) }
}

// fileCell builds a changed file. A click opens the file, and in the review, which
// gives the one selected, it selects its diff, of a deleted file too.
func (v *filesView) fileCell(f timeline.FileChange, selected *ui.Signal[string]) {
	a, kind := v.a, changeSigns[changeKindOf(f)]
	ink, hover := a.look.text, ground
	if f.Deleted {
		ink = a.look.muted
	}
	if f.Deleted && selected == nil {
		hover = s.Of()
	}
	cell := a.rowCell("changed-"+f.Path, filepath.Base(f.Path)+", "+kind.word(), hover).Tooltip(f.Path)
	if selected != nil {
		cell.Style(s.When(func() bool { return selected.Get() == f.Path }, s.Background(a.look.fill2)))
		cell.OnClick(func() { selected.Set(f.Path) })
	} else if !f.Deleted {
		cell.OnClick(func() { a.opener.openFile(f.Path) })
	}
	cell.Children(func() {
		ui.Box().Style(s.Padding(factTop, 0, 0, 0), s.NoShrink(true)).Children(func() { a.mark(kind.mark, kind.ink, iconSize) })
		a.rowText(filepath.Base(f.Path), ink, func() string { return v.folderOf(f.Path) }, s.Of())
		v.fileLines(linesOf(f))
	})
	v.fileMenu(cell, f)
	a.cards.followRow(cell, f.Path)
}

// fileLines builds the lines added to a file and those removed from it.
func (v *filesView) fileLines(c changeCount) {
	ui.Row().Style(s.Padding(factTop, 0, 0, 0), s.Gap(cardMark), s.NoShrink(true)).Children(func() {
		for _, lines := range []string{c.up(), c.down()} {
			if lines != "" {
				v.a.figures(lines, v.a.look.muted)
			}
		}
	})
}

// folderOf writes the folder of a file of the open conversation: from the
// name of the conversation's own folder on, or, in a Workspace, from the name
// of the bound folder that holds it, or whole outside them.
func (v *filesView) folderOf(path string) string {
	a := v.a
	root, dir := a.here(), filepath.Dir(path)
	if w, ok := a.spaces.places().byDir(root); ok {
		// A Workspace's own directory is no folder the person knows, so a file
		// is written from the bound folder that holds it.
		if folder, in := a.spaces.folderIn(w, dir); in {
			root = folder
		}
	}
	rest, err := filepath.Rel(root, dir)
	if err != nil || root == a.cfg.Home || !filepath.IsLocal(rest) {
		return a.short(dir)
	}
	return filepath.Join(filepath.Base(root), rest)
}

// fileMenu gives a changed file its menu: its path, Finder while the file is
// there, and then what the card's menu offers.
func (v *filesView) fileMenu(cell ui.Element, f timeline.FileChange) {
	a := v.a
	c := ui.Current()
	a.cards.cardRowMenu(cell, cardFiles, func(m *letterMenu) {
		if a.panes.shown() != paneInspection {
			m.Item("View diff", ui.KeyD).Icon(iconToolEdit).OnClick(func() { a.panes.showInspection(inspectionTarget{card: cardFiles, item: f.Path}) })
		}
		m.Item("Copy path", ui.KeyC).OnClick(func() { c.WriteClipboard(f.Path) })
		if !f.Deleted {
			a.opener.revealItem(m, f.Path)
		}
	})
}
