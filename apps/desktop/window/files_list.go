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

// filesList builds the files of the large card, a few of them in view.
func (v *filesView) filesList(columns func() int) {
	rows := func() []fileItem { return v.changes.Get().rows() }
	rowList(rows, fitted(columns, func() int { return len(rows()) }), listShown, func(it fileItem) {
		fileRowCell(it, v.fileCell, func(it usedItem) { v.a.cards.usedCell(cardFiles, it) })
	})
}

// fileRowCell builds one row of the files with the cell of its kind.
func fileRowCell(it fileItem, change func(timeline.FileChange), read func(usedItem)) {
	switch it.kind {
	case fileMore:
		label(grouped(it.more)+" more").Style(s.Padding(0, listPad), s.Grow(1), s.Basis(0))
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

// fileCell builds a changed file. A click opens what the conversation did to it, of
// a deleted file too.
func (v *filesView) fileCell(f timeline.FileChange) {
	a, kind := v.a, changeSigns[changeKindOf(f)]
	ink := colors.text
	if f.Deleted {
		ink = colors.muted
	}
	cell := rowCell("changed-"+f.Path, filepath.Base(f.Path)+", "+kind.word(), ground).Tooltip(a.short(f.Path)).OnClick(func() { a.viewChange(f.Path) })
	a.room.besideOverview(cell)
	cell.Children(func() {
		rowLead(kind.mark, kind.ink, cardMarkGap, func() {
			rowText(filepath.Base(f.Path), ink, func() string { return v.folderOf(f.Path) }, s.Of())
		})
		fileCounts(linesOf(f))
	})
	v.fileMenu(cell, f)
	a.cards.followRow(cell, f.Path)
}

// fileCounts builds the lines added to a file and those removed from it.
func fileCounts(c changeCount) {
	ui.Row().Style(s.Padding(factTop, 0, 0, 0), s.Gap(cardMark), s.NoShrink(true)).Children(func() {
		for _, lines := range []string{c.up(), c.down()} {
			if lines != "" {
				figures(lines, colors.muted)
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
